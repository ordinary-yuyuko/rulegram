package llmupstreams

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/madousho-ai/madoumaki/internal/backoff"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	KeyTypePlatform = "platform"
	KeyTypeGroup    = "group"
)

const (
	SourceBlueprint = "blueprint"
	SourceDryRun    = "dry_run"
)

type InvokeRequest struct {
	GroupID     int64
	LLMUpstream LLMUpstreamRef
	Model       ModelChoice
	Content     json.RawMessage
	Questions   []llmclient.Question
	TaskRef     string
	Images      []llmclient.Image
	Source      string
}

type InvokeResult struct {
	Answers           map[string]llmclient.Answer
	Model             string
	InputTokens       *int64
	OutputTokens      *int64
	CacheTokens       *int64
	Duration          time.Duration
	KeyType           string
	Requests          int
	LLMUpstreamName   string
	Response          json.RawMessage
	ResponseTruncated bool
	Protocol          string
	Attempts          []Attempt
}

type invokeTarget struct {
	target  llmclient.Target
	owner   string
	ct      []byte
	kindTag byte
	rev     int64
	preset  *store.LLMUpstreamPreset
	name    string
	retry   RetrySettings
	limits  LimitSettings
	quota   QuotaLimit
}

func (s *Service) Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error) {
	log := s.o.Log.With("group", req.GroupID, "llm_upstream_kind", req.LLMUpstream.Kind, "llm_upstream", req.LLMUpstream.ID)
	base := InvokeResult{Model: req.Model.ModelID}
	switch req.LLMUpstream.Kind {
	case store.LLMUpstreamKindPlatform:
		base.KeyType = KeyTypePlatform
	case store.LLMUpstreamKindGroup:
		base.KeyType = KeyTypeGroup
	}
	rejected := func(r *RejectionError) (InvokeResult, error) {
		log.DebugContext(ctx, "invoke rejected", "reason", r.Reason)
		return base, r
	}

	if !llmclient.ValidContent(req.Content) {
		return rejected(reject(ReasonContentEmpty))
	}
	if llmclient.ValidateQuestions(req.Questions) != nil {
		return rejected(reject(ReasonQuestionsInvalid))
	}

	c, err := s.check(ctx, req.GroupID, req.LLMUpstream, req.Model)
	if err != nil {
		return base, err
	}
	if c.it != nil {
		base.LLMUpstreamName = c.it.name
	}
	if c.it != nil && c.it.preset != nil {
		base.Model = c.it.preset.ModelID
	}
	if c.rej != nil && !c.usable {
		return rejected(c.rej)
	}
	// images_not_allowed and the quota check must come before writing usage and decrypting the key: placed
	// later, a rejected call would still leave a usage row.
	if c.it != nil && len(req.Images) > 0 && !c.AllowImages {
		return rejected(reject(ReasonImagesNotAllowed))
	}
	if c.rej != nil {
		return rejected(c.rej)
	}
	it, modelID, params := c.it, c.modelID, c.params
	base.Model = modelID

	// The quota is checked once, before the key is decrypted: moved into the retry loop, every retry would add a
	// usage query that gives the same answer.
	if req.LLMUpstream.Kind == store.LLMUpstreamKindPlatform && it.quota.Kind == QuotaKindLimited {
		if err := s.invokeQuota(ctx, log, req, it.quota); err != nil {
			return base, err
		}
	}

	key, err := s.o.Key.Open(it.owner, it.ct)
	if err != nil {
		log.ErrorContext(ctx, "decrypt LLM upstream key failed")
		return base, fmt.Errorf("llmupstreams: open key of %s: %w", it.owner, err)
	}
	it.target.Key = string(key)
	it.target.Identity = s.identity(ctx, log)

	keyType := base.KeyType
	llm := !llmclient.IsDecisionProtocol(it.target.Protocol)
	markKey := kv.ToolModeKey(it.kindTag, req.LLMUpstream.ID, it.rev, modelID)
	e := EffectiveOf(it.retry, s.o.Defaults)
	it.target.Timeout = e.Timeout
	platform := req.LLMUpstream.Kind == store.LLMUpstreamKindPlatform
	if platform {
		it.target.Gate = s.gate(req.LLMUpstream.ID, it.limits, e.Timeout, log)
	}

	var (
		res      llmclient.DecisionResult
		derr     error
		total    time.Duration
		requests int
		attempts []Attempt
	)
	for n := 1; ; n++ {
		started := time.Now()
		toolMode := llm && s.toolMode(ctx, log, markKey, modelID)

		res, derr = s.o.Upstream.Decide(ctx, it.target, llmclient.DecisionRequest{
			ModelID: modelID, Params: params, Content: req.Content, Questions: req.Questions, ToolMode: toolMode, Images: req.Images,
		})

		s.updateToolMark(ctx, log, res, markKey, modelID)

		// Usage is written as each attempt ends: collected and written after the loop, the rows of requests
		// already sent would be lost when the task times out between two attempts.
		s.recordUsage(req.GroupID, req.LLMUpstream, keyType, modelID, req.TaskRef, req.Source, res.Records)

		dur, waited, mode := sumRecords(res.Records)
		total += dur
		requests += len(res.Records)

		ue := logUpstreamError(ctx, log, derr, modelID, mode, dur, n)
		if len(res.Records) == 0 {
			break
		}
		a := Attempt{StartedAt: started, Duration: dur, Waited: waited, Outcome: attemptOutcome(derr, res.Records), Requests: len(res.Records)}
		if ue != nil {
			a.RetryAfter = ue.RetryAfter
		}
		attempts = append(attempts, a)
		last := &attempts[len(attempts)-1]
		if !shouldRetry(ctx, derr) {
			break
		}
		if platform && a.Outcome == llmclient.KindRateLimited && a.RetryAfter > 0 {
			s.pause(ctx, req.LLMUpstream.ID, a.RetryAfter, log)
		}
		if n > e.MaxRetries {
			last.Stop = StopRetriesExhausted
			break
		}
		wait := a.RetryAfter
		if wait <= 0 {
			wait = backoff.Delay(e.Backoff, n)
		}
		if err := s.o.Sleep(ctx, wait); err != nil {
			if errors.Is(err, backoff.ErrTooLong) {
				last.Stop = StopWaitExceedsDeadline
			}
			break
		}
	}

	if derr != nil {
		base.Duration, base.Requests = total, requests
		base.Response, base.ResponseTruncated = res.Response, res.ResponseTruncated
		base.Attempts = attempts
		return base, derr
	}

	out := InvokeResult{
		Answers:           res.Answers,
		Model:             res.Model,
		InputTokens:       res.InputTokens,
		OutputTokens:      res.OutputTokens,
		CacheTokens:       res.CacheTokens,
		Duration:          total,
		KeyType:           keyType,
		Requests:          requests,
		LLMUpstreamName:   base.LLMUpstreamName,
		Response:          res.Response,
		ResponseTruncated: res.ResponseTruncated,
		Protocol:          it.target.Protocol,
		Attempts:          attempts,
	}
	if out.Model == "" {
		out.Model = modelID
	}
	return out, nil
}

func (s *Service) invokeQuota(ctx context.Context, log *slog.Logger, req InvokeRequest, q QuotaLimit) error {
	err := s.checkQuota(ctx, req.GroupID, req.LLMUpstream.ID, q)
	if err == nil {
		return nil
	}
	if qe, ok := errors.AsType[*QuotaError](err); ok {
		log.DebugContext(ctx, "invoke rejected", "reason", "quota_exhausted", "meter", qe.Meter, "used", qe.Used, "limit", qe.Limit)
	} else {
		log.ErrorContext(ctx, "read quota usage failed", "err", err)
	}
	return err
}

func (s *Service) toolMode(ctx context.Context, log *slog.Logger, markKey, modelID string) bool {
	ok, err := s.o.KV.Exists(ctx, markKey)
	if err != nil {
		log.WarnContext(ctx, "read tool mode mark failed", "model", modelID, "err", err)
	}
	return ok && err == nil
}

func (s *Service) updateToolMark(ctx context.Context, log *slog.Logger, res llmclient.DecisionResult, markKey, modelID string) {
	if res.SwitchedToTool {
		log.InfoContext(ctx, "switched to tool calling", "model", modelID)
		if err := s.o.KV.SetTTL(context.WithoutCancel(ctx), markKey, s.o.ToolModeTTL); err != nil {
			log.WarnContext(ctx, "write tool mode mark failed", "model", modelID, "err", err)
		}
	}
	if res.ToolAlsoFailed {
		log.InfoContext(ctx, "tool calling also failed, mark removed", "model", modelID)
		if err := s.o.KV.Del(context.WithoutCancel(ctx), markKey); err != nil {
			log.WarnContext(ctx, "delete tool mode mark failed", "model", modelID, "err", err)
		}
	}
}

func sumRecords(records []llmclient.RequestRecord) (dur, waited time.Duration, mode string) {
	for _, r := range records {
		dur += r.Duration
		waited += r.Waited
		mode = r.Mode
	}
	return dur, waited, mode
}

func logUpstreamError(ctx context.Context, log *slog.Logger, derr error, modelID, mode string, dur time.Duration, n int) *llmclient.Error {
	var ue *llmclient.Error
	if derr != nil && errors.As(derr, &ue) {
		attrs := []any{"model", modelID, "mode", mode, "kind", ue.Kind, "status", ue.Status, "reason", ue.Reason, "duration_ms", dur.Milliseconds(), "attempt", n}
		log.WarnContext(ctx, "upstream error", attrs...)
		if ue.Snippet != "" {
			log.DebugContext(ctx, "upstream error snippet", append(attrs, "snippet", ue.Snippet)...)
		}
	}
	return ue
}

func (s *Service) checkQuota(ctx context.Context, groupID, upstreamID int64, q QuotaLimit) error {
	start, next := PeriodBounds(s.o.Clock(), q.Period, s.o.Location)
	t, err := store.QuotaUsage(ctx, s.o.DB, groupID, upstreamID, start)
	if err != nil {
		return fmt.Errorf("llmupstreams: quota usage: %w", err)
	}
	if m := exhausted(q.Meters(t)); m != nil {
		return &QuotaError{ResetAt: next, Unit: q.Unit, Meter: m.Name, Limit: m.Limit, Used: m.Used}
	}
	return nil
}
