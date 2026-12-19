package llmupstreams

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/secrets"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const (
	KeyTypePlatform = "platform"
	KeyTypeGroup    = "group"
)

type InvokeRequest struct {
	GroupID     int64
	LLMUpstream LLMUpstreamRef
	Model       ModelChoice
	Content     string
	Questions   []llmclient.Question
	TaskRef     string
}

type InvokeResult struct {
	Answers      map[string]llmclient.Answer
	Model        string
	InputTokens  *int64
	OutputTokens *int64
	Duration     time.Duration
	KeyType      string
}

type invokeTarget struct {
	target  llmclient.Target
	owner   string
	ct      []byte
	kindTag byte
	rev     int64
	preset  *store.LLMUpstreamPreset
}

func (s *Service) Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error) {
	log := s.o.Log.With("group", req.GroupID, "llm_upstream_kind", req.LLMUpstream.Kind, "llm_upstream", req.LLMUpstream.ID)
	rejected := func(r *Rejection) (InvokeResult, error) {
		log.DebugContext(ctx, "invoke rejected", "reason", r.Reason)
		return InvokeResult{}, r
	}

	if strings.TrimSpace(req.Content) == "" {
		return rejected(reject(ReasonContentEmpty))
	}
	if llmclient.ValidateQuestions(req.Questions) != nil {
		return rejected(reject(ReasonQuestionsInvalid))
	}

	it, rej, err := s.resolveInvoke(ctx, req)
	if err != nil {
		return InvokeResult{}, err
	}
	if rej != nil {
		return rejected(rej)
	}

	modelID, params, rej := Accept(req.LLMUpstream.Kind, it.target.Protocol, req.Model, it.preset, req.LLMUpstream.ID)
	if rej != nil {
		return rejected(rej)
	}

	key, err := s.o.Key.Open(it.owner, it.ct)
	if err != nil {
		log.ErrorContext(ctx, "decrypt LLM upstream key failed")
		return InvokeResult{}, fmt.Errorf("llmupstreams: open key of %s: %w", it.owner, err)
	}
	it.target.Key = string(key)

	keyType := KeyTypePlatform
	if req.LLMUpstream.Kind == store.LLMUpstreamKindGroup {
		keyType = KeyTypeGroup
	}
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
		ModelID: modelID, Params: params, Content: req.Content, Questions: req.Questions, ToolMode: toolMode,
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

	s.recordUsage(req.GroupID, req.LLMUpstream, keyType, modelID, req.TaskRef, res.Records)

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
		return InvokeResult{}, derr
	}

	out := InvokeResult{
		Answers:      res.Answers,
		Model:        res.Model,
		InputTokens:  res.InputTokens,
		OutputTokens: res.OutputTokens,
		Duration:     total,
		KeyType:      keyType,
	}
	if out.Model == "" {
		out.Model = modelID
	}
	return out, nil
}

func (s *Service) resolveInvoke(ctx context.Context, req InvokeRequest) (*invokeTarget, *Rejection, error) {
	switch req.LLMUpstream.Kind {
	case store.LLMUpstreamKindPlatform:
		c, err := store.GetLLMUpstream(ctx, s.o.DB, req.LLMUpstream.ID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, reject(ReasonLLMUpstreamNotFound), nil
		}
		if err != nil {
			return nil, nil, err
		}
		presets, err := store.ListLLMUpstreamPresets(ctx, s.o.DB, c.ID)
		if err != nil {
			return nil, nil, err
		}
		if ok, reason := ResolvePlatform(*c, len(presets)); !ok {
			return nil, reject(reason), nil
		}
		it := &invokeTarget{
			target:  llmclient.Target{Protocol: c.Protocol, BaseURL: c.BaseURL},
			owner:   secrets.LLMUpstreamOwner(c.ID),
			ct:      c.KeyCiphertext,
			kindTag: 'p',
			rev:     c.Rev,
		}
		for i := range presets {
			if req.Model.PresetID != 0 && presets[i].ID == req.Model.PresetID {
				it.preset = &presets[i]
			}
		}
		return it, nil, nil
	case store.LLMUpstreamKindGroup:
		gc, err := store.GetGroupLLMUpstream(ctx, s.o.DB, req.GroupID, req.LLMUpstream.ID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, reject(ReasonLLMUpstreamNotFound), nil
		}
		if err != nil {
			return nil, nil, err
		}
		found, ok, reason := ResolveGroup(*gc, gc.Template, req.GroupID)
		if !found {
			return nil, reject(ReasonLLMUpstreamNotFound), nil
		}
		if !ok {
			return nil, reject(reason), nil
		}
		return &invokeTarget{
			target:  llmclient.Target{Protocol: gc.Template.Protocol, BaseURL: gc.Template.BaseURL},
			owner:   secrets.GroupLLMUpstreamOwner(gc.ID),
			ct:      gc.KeyCiphertext,
			kindTag: 'g',
		}, nil, nil
	}
	return nil, reject(ReasonLLMUpstreamNotFound), nil
}
