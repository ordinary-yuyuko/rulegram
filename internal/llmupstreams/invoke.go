package llmupstreams

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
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
	Duration          time.Duration
	KeyType           string
	Requests          int
	LLMUpstreamName   string
	Response          json.RawMessage
	ResponseTruncated bool
	Protocol          string
}

type invokeTarget struct {
	target  llmclient.Target
	owner   string
	ct      []byte
	kindTag byte
	rev     int64
	preset  *store.LLMUpstreamPreset
	name    string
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
	rejected := func(r *Rejection) (InvokeResult, error) {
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
	// images_not_allowed must come before writing usage and decrypting the key: placed later, a rejected
	// call would still leave a usage row.
	if c.it != nil && len(req.Images) > 0 && !c.AllowImages {
		return rejected(reject(ReasonImagesNotAllowed))
	}
	if c.rej != nil {
		return rejected(c.rej)
	}
	it, modelID, params := c.it, c.modelID, c.params
	base.Model = modelID

	key, err := s.o.Key.Open(it.owner, it.ct)
	if err != nil {
		log.ErrorContext(ctx, "decrypt LLM upstream key failed")
		return base, fmt.Errorf("llmupstreams: open key of %s: %w", it.owner, err)
	}
	it.target.Key = string(key)

	keyType := base.KeyType
	llm := it.target.Protocol != store.ProtocolJev
	markKey := kv.ToolModeKey(it.kindTag, req.LLMUpstream.ID, it.rev, modelID)
	toolMode := false
	if llm {
		ok, err := s.o.KV.Exists(ctx, markKey)
		if err != nil {
			log.WarnContext(ctx, "read tool mode mark failed", "model", modelID, "err", err)
		}
		toolMode = ok && err == nil
	}

	res, derr := s.o.Upstream.Decide(ctx, it.target, llmclient.DecisionRequest{
		ModelID: modelID, Params: params, Content: req.Content, Questions: req.Questions, ToolMode: toolMode, Images: req.Images,
	})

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

	s.recordUsage(req.GroupID, req.LLMUpstream, keyType, modelID, req.TaskRef, req.Source, res.Records)

	var total time.Duration
	mode := ""
	for _, r := range res.Records {
		total += r.Duration
		mode = r.Mode
	}

	if derr != nil {
		var ue *llmclient.Error
		if errors.As(derr, &ue) {
			attrs := []any{"model", modelID, "mode", mode, "kind", ue.Kind, "status", ue.Status, "reason", ue.Reason, "duration_ms", total.Milliseconds()}
			log.WarnContext(ctx, "upstream error", attrs...)
			if ue.Snippet != "" {
				log.DebugContext(ctx, "upstream error snippet", append(attrs, "snippet", ue.Snippet)...)
			}
		}
		base.Duration, base.Requests = total, len(res.Records)
		base.Response, base.ResponseTruncated = res.Response, res.ResponseTruncated
		return base, derr
	}

	out := InvokeResult{
		Answers:           res.Answers,
		Model:             res.Model,
		InputTokens:       res.InputTokens,
		OutputTokens:      res.OutputTokens,
		Duration:          total,
		KeyType:           keyType,
		Requests:          len(res.Records),
		LLMUpstreamName:   base.LLMUpstreamName,
		Response:          res.Response,
		ResponseTruncated: res.ResponseTruncated,
		Protocol:          it.target.Protocol,
	}
	if out.Model == "" {
		out.Model = modelID
	}
	return out, nil
}
