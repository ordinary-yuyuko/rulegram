package llmupstreams

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/secrets"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type NodeCheck struct {
	Found       bool
	PresetFound bool
	Reason      string
	Protocol    string
	AllowImages bool
}

type checked struct {
	NodeCheck
	rej     *Rejection
	usable  bool
	it      *invokeTarget
	modelID string
	params  json.RawMessage
}

func (s *Service) Check(ctx context.Context, groupID int64, ref LLMUpstreamRef, m ModelChoice) (NodeCheck, error) {
	c, err := s.check(ctx, groupID, ref, m)
	if err != nil {
		return NodeCheck{}, err
	}
	return c.NodeCheck, nil
}

func (s *Service) AcceptsImages(ctx context.Context, groupID int64, ref LLMUpstreamRef) (bool, error) {
	c, err := s.check(ctx, groupID, ref, ModelChoice{})
	if err != nil {
		return false, err
	}
	return c.Found && c.usable && c.AllowImages, nil
}

func (s *Service) check(ctx context.Context, groupID int64, ref LLMUpstreamRef, m ModelChoice) (checked, error) {
	notFound := checked{rej: reject(ReasonLLMUpstreamNotFound)}
	var (
		it           *invokeTarget
		resolveRsn   string
		presetsKnown bool
		allowImages  bool
	)
	switch ref.Kind {
	case store.LLMUpstreamKindPlatform:
		c, err := store.GetLLMUpstream(ctx, s.o.DB, ref.ID)
		if errors.Is(err, store.ErrNotFound) {
			return notFound, nil
		}
		if err != nil {
			return checked{}, err
		}
		presets, err := store.ListLLMUpstreamPresets(ctx, s.o.DB, c.ID)
		if err != nil {
			return checked{}, err
		}
		ex, err := store.GetGroupQuota(ctx, s.o.DB, c.ID, groupID)
		if errors.Is(err, store.ErrNotFound) {
			ex = nil
		} else if err != nil {
			return checked{}, err
		}
		if ok, reason := ResolvePlatform(*c, len(presets), ex); !ok {
			resolveRsn = reason
		}
		it = &invokeTarget{
			target:  llmclient.Target{Protocol: c.Protocol, BaseURL: c.BaseURL},
			owner:   secrets.LLMUpstreamOwner(c.ID),
			ct:      c.KeyCiphertext,
			kindTag: 'p',
			rev:     c.Rev,
			name:    c.Name,
			retry:   RetrySettings{TimeoutMS: c.TimeoutMS, MaxRetries: c.MaxRetries, RetryBackoffMS: c.RetryBackoffMS},
			limits:  platformLimits(*c),
			quota:   EffectiveQuota(*c, ex),
		}
		for i := range presets {
			if m.PresetID != 0 && presets[i].ID == m.PresetID {
				it.preset = &presets[i]
			}
		}
		presetsKnown = true
		allowImages = c.AllowImages
	case store.LLMUpstreamKindGroup:
		gc, err := store.GetGroupLLMUpstream(ctx, s.o.DB, groupID, ref.ID)
		if errors.Is(err, store.ErrNotFound) {
			return notFound, nil
		}
		if err != nil {
			return checked{}, err
		}
		bs := s.byok(ctx, s.o.Log)
		found, ok, reason := ResolveGroup(*gc, groupID, bs.custom)
		if !found {
			return notFound, nil
		}
		if !ok {
			resolveRsn = reason
		}
		protocol, baseURL := groupEndpoint(*gc)
		it = &invokeTarget{
			target:  llmclient.Target{Protocol: protocol, BaseURL: baseURL, Proxy: bs.proxy},
			owner:   secrets.GroupLLMUpstreamOwner(gc.ID),
			ct:      gc.KeyCiphertext,
			kindTag: 'g',
			name:    gc.Name,
			retry:   RetrySettings{TimeoutMS: gc.TimeoutMS, MaxRetries: gc.MaxRetries, RetryBackoffMS: gc.RetryBackoffMS},
		}
		allowImages = gc.AllowImages
	default:
		return notFound, nil
	}

	out := checked{NodeCheck: NodeCheck{Found: true, PresetFound: true, Protocol: it.target.Protocol, AllowImages: allowImages}, it: it, usable: resolveRsn == ""}
	modelID, params, arej := Accept(ref.Kind, it.target.Protocol, m, it.preset, ref.ID)
	if presetsKnown && arej != nil && arej.Reason == ReasonPresetNotFound {
		out.PresetFound = false
	}
	switch {
	case resolveRsn != "":
		out.Reason = resolveRsn
		out.rej = reject(resolveRsn)
	case arej != nil:
		out.rej = arej
		switch arej.Reason {
		case ReasonParamsInvalid, ReasonParamsProtected, ReasonParamsNotInPreset:
			out.Reason = arej.Reason
		}
	default:
		out.modelID, out.params = modelID, params
	}
	return out, nil
}
