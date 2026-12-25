package llmupstreams

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const maxModelIDLen = 200

type CreatePresetInput struct {
	DisplayName string
	ModelID     string
	ExtraParams *string
}

type UpdatePresetInput struct {
	DisplayName *string
	ModelID     *string
	ExtraParams *string
}

func validModelID(s string) (string, string) {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return "", CodeRequired
	case llmclient.ValidModelID(s):
		return s, ""
	case utf8.ValidString(s) && utf8.RuneCountInString(s) > maxModelIDLen:
		return "", CodeTooLong
	}
	return "", CodeInvalidChars
}

func validPresetParams(protocol, raw string) (string, []FieldError) {
	norm, code := llmclient.NormalizeParams(raw)
	if code != "" {
		return "", []FieldError{{"extra_params", code}}
	}
	if llmclient.IsDecisionProtocol(protocol) && norm != "{}" {
		return "", []FieldError{{"extra_params", CodeNotSupported}}
	}
	var fields []FieldError
	for _, f := range llmclient.ProtectedIn(protocol, json.RawMessage(norm)) {
		fields = append(fields, FieldError{"extra_params." + f, CodeProtectedField})
	}
	return norm, fields
}

func (s *Service) CreatePreset(ctx context.Context, by, llmUpstreamID int64, in CreatePresetInput) (*PresetView, error) {
	var fields []FieldError
	name, code := validName(in.DisplayName)
	if code != "" {
		fields = append(fields, FieldError{"display_name", code})
	}
	modelID, code := validModelID(in.ModelID)
	if code != "" {
		fields = append(fields, FieldError{"model_id", code})
	}
	var m store.LLMUpstreamPreset
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		c, err := store.LockLLMUpstream(ctx, tx, llmUpstreamID)
		if err != nil {
			return err
		}
		params := "{}"
		if in.ExtraParams != nil {
			var pf []FieldError
			params, pf = validPresetParams(c.Protocol, *in.ExtraParams)
			fields = append(fields, pf...)
		}
		if err := invalid(fields); err != nil {
			return err
		}
		now := s.o.Clock()
		m = store.LLMUpstreamPreset{
			LLMUpstreamID: llmUpstreamID, DisplayName: name, ModelID: modelID, ExtraParams: params,
			CreatedBy: by, CreatedAt: now, UpdatedAt: now,
		}
		if err := store.CreateLLMUpstreamPreset(ctx, tx, &m); err != nil {
			return nameTaken(err)
		}
		return store.BumpLLMUpstreamRev(ctx, tx, llmUpstreamID)
	})
	if err != nil {
		return nil, err
	}
	v := presetView(m)
	return &v, nil
}

func (s *Service) UpdatePreset(ctx context.Context, by, llmUpstreamID, presetID int64, in UpdatePresetInput) (*PresetView, error) {
	var fields []FieldError
	var name, modelID, code string
	if in.DisplayName != nil {
		if name, code = validName(*in.DisplayName); code != "" {
			fields = append(fields, FieldError{"display_name", code})
		}
	}
	if in.ModelID != nil {
		if modelID, code = validModelID(*in.ModelID); code != "" {
			fields = append(fields, FieldError{"model_id", code})
		}
	}
	var m *store.LLMUpstreamPreset
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		c, err := store.LockLLMUpstream(ctx, tx, llmUpstreamID)
		if err != nil {
			return err
		}
		m, err = store.GetLLMUpstreamPreset(ctx, tx, llmUpstreamID, presetID)
		if err != nil {
			return err
		}
		var params string
		if in.ExtraParams != nil {
			var pf []FieldError
			params, pf = validPresetParams(c.Protocol, *in.ExtraParams)
			fields = append(fields, pf...)
		}
		if err := invalid(fields); err != nil {
			return err
		}
		var cols []string
		if in.DisplayName != nil {
			m.DisplayName = name
			cols = append(cols, "display_name")
		}
		if in.ModelID != nil {
			m.ModelID = modelID
			cols = append(cols, "model_id")
		}
		if in.ExtraParams != nil {
			m.ExtraParams = params
			cols = append(cols, "extra_params")
		}
		if len(cols) == 0 {
			return nil
		}
		m.UpdatedAt = s.o.Clock()
		cols = append(cols, "updated_at")
		if err := store.UpdateLLMUpstreamPreset(ctx, tx, m, cols...); err != nil {
			return nameTaken(err)
		}
		return store.BumpLLMUpstreamRev(ctx, tx, llmUpstreamID)
	})
	if err != nil {
		return nil, err
	}
	v := presetView(*m)
	return &v, nil
}

func (s *Service) DeletePreset(ctx context.Context, by, llmUpstreamID, presetID int64) error {
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := store.LockLLMUpstream(ctx, tx, llmUpstreamID); err != nil {
			return err
		}
		if err := store.DeleteLLMUpstreamPreset(ctx, tx, llmUpstreamID, presetID); err != nil {
			return err
		}
		return store.BumpLLMUpstreamRev(ctx, tx, llmUpstreamID)
	})
}
