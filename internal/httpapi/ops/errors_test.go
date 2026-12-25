package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/profiles"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/retention"
)

func TestMapErrOpError(t *testing.T) {
	cases := []struct {
		in     *llmupstreams.OpError
		status int
		locs   []string
		msgs   []string
	}{
		{
			in: &llmupstreams.OpError{Reason: llmupstreams.ReasonInvalidInput, Fields: []llmupstreams.FieldError{
				{Field: "name", Code: llmupstreams.CodeRequired},
				{Field: "extra_params.model", Code: llmupstreams.CodeProtectedField},
			}},
			status: http.StatusUnprocessableEntity,
			locs:   []string{"body.name", "body.extra_params.model"},
			msgs:   []string{"required", "protected_field"},
		},
		{
			in:     &llmupstreams.OpError{Reason: llmupstreams.ReasonTemplateInUse, Msg: "used by 3 groups"},
			status: http.StatusConflict,
		},
		{
			in: &llmupstreams.OpError{Reason: llmupstreams.ReasonInUse, Fields: []llmupstreams.FieldError{
				{Field: "blueprints/1/nodes/2", Code: "BP / Node"},
			}},
			status: http.StatusConflict,
			locs:   []string{"blueprints/1/nodes/2"},
			msgs:   []string{"BP / Node"},
		},
	}
	for _, c := range cases {
		err := mapErr(fmt.Errorf("wrapped: %w", c.in))
		var hw huma.HeadersError
		if !errors.As(err, &hw) {
			t.Fatalf("%s: no headers: %T", c.in.Reason, err)
		}
		if got := hw.GetHeaders().Get("X-Madoumaki-Reason"); got != c.in.Reason {
			t.Fatalf("%s: reason header = %q", c.in.Reason, got)
		}
		var m *huma.ErrorModel
		if !errors.As(err, &m) {
			t.Fatalf("%s: not ErrorModel: %T", c.in.Reason, err)
		}
		if m.Status != c.status || m.Detail != c.in.Msg {
			t.Fatalf("%s: status=%d detail=%q", c.in.Reason, m.Status, m.Detail)
		}
		var locs, msgs []string
		for _, d := range m.Errors {
			locs = append(locs, d.Location)
			msgs = append(msgs, d.Message)
		}
		if !reflect.DeepEqual(locs, c.locs) || !reflect.DeepEqual(msgs, c.msgs) {
			t.Fatalf("%s: errors = %+v", c.in.Reason, m.Errors)
		}
	}
}

func TestMapErrBlueprintOpError(t *testing.T) {
	cases := []struct {
		in     *blueprint.OpError
		status int
		locs   []string
		msgs   []string
	}{
		{
			in:     &blueprint.OpError{Reason: blueprint.ReasonInvalidInput, Fields: []blueprint.FieldError{{Field: "name", Code: "required"}}},
			status: http.StatusUnprocessableEntity,
			locs:   []string{"body.name"},
			msgs:   []string{"required"},
		},
		{
			in: &blueprint.OpError{Reason: blueprint.ReasonGraphInvalid, Fields: []blueprint.FieldError{
				{Field: "nodes/k3f9a2/config/questions/0/instructions", Code: "required"},
				{Field: "edges", Code: "cycle"},
			}},
			status: http.StatusUnprocessableEntity,
			locs:   []string{"nodes/k3f9a2/config/questions/0/instructions", "edges"},
			msgs:   []string{"required", "cycle"},
		},
		{in: &blueprint.OpError{Reason: blueprint.ReasonNameTaken}, status: http.StatusConflict},
		{in: &blueprint.OpError{Reason: blueprint.ReasonLimitReached, Msg: "blueprints: 50"}, status: http.StatusConflict},
		{in: &blueprint.OpError{Reason: blueprint.ReasonVersionConflict, Msg: "current version 3"}, status: http.StatusConflict},
		{in: &blueprint.OpError{Reason: blueprint.ReasonLayoutChanged}, status: http.StatusConflict},
		{in: &blueprint.OpError{Reason: blueprint.ReasonFolderIsDefault}, status: http.StatusConflict},
		{in: &blueprint.OpError{Reason: blueprint.ReasonFolderEmpty}, status: http.StatusConflict},
		{in: &blueprint.OpError{Reason: blueprint.ReasonFolderNotFound}, status: http.StatusConflict},
	}
	for _, c := range cases {
		err := mapErr(fmt.Errorf("wrapped: %w", c.in))
		var hw huma.HeadersError
		if !errors.As(err, &hw) {
			t.Fatalf("%s: no headers: %T", c.in.Reason, err)
		}
		if got := hw.GetHeaders().Get("X-Madoumaki-Reason"); got != c.in.Reason {
			t.Fatalf("%s: reason header = %q", c.in.Reason, got)
		}
		var m *huma.ErrorModel
		if !errors.As(err, &m) {
			t.Fatalf("%s: not ErrorModel: %T", c.in.Reason, err)
		}
		if m.Status != c.status || m.Detail != c.in.Msg {
			t.Fatalf("%s: status=%d detail=%q", c.in.Reason, m.Status, m.Detail)
		}
		var locs, msgs []string
		for _, d := range m.Errors {
			locs = append(locs, d.Location)
			msgs = append(msgs, d.Message)
		}
		if !reflect.DeepEqual(locs, c.locs) || !reflect.DeepEqual(msgs, c.msgs) {
			t.Fatalf("%s: errors = %+v", c.in.Reason, m.Errors)
		}
	}
}

func TestMapErrInvalidInput(t *testing.T) {
	cases := []struct {
		in       error
		loc, msg string
	}{
		{fmt.Errorf("w: %w", groups.ErrInvalidLimit), "body", "out_of_range"},
		{&profiles.InvalidInputError{Kind: profiles.KindSender, Code: profiles.CodeOutOfRange}, "body.kinds", "out_of_range"},
		{&profiles.InvalidInputError{Kind: "x", Code: profiles.CodeUnknownKind}, "body.kinds", "unknown_kind"},
	}
	for _, c := range cases {
		err := mapErr(c.in)
		var hw huma.HeadersError
		if !errors.As(err, &hw) || hw.GetHeaders().Get("X-Madoumaki-Reason") != "invalid_input" {
			t.Fatalf("%v: reason header missing: %T", c.in, err)
		}
		var m *huma.ErrorModel
		if !errors.As(err, &m) || m.Status != http.StatusUnprocessableEntity || len(m.Errors) != 1 {
			t.Fatalf("%v: %+v", c.in, m)
		}
		if m.Errors[0].Location != c.loc || m.Errors[0].Message != c.msg {
			t.Fatalf("%v: %+v", c.in, m.Errors[0])
		}
	}
}

func TestMapErrGraphProblemValue(t *testing.T) {
	ip := func(n int) *int { return &n }
	cases := []struct {
		name string
		in   blueprint.FieldError
		want string
	}{
		{"plain", blueprint.FieldError{Field: "nodes/d/ref", Code: "ref_invalid"}, ""},
		{"param", blueprint.FieldError{Field: "edges/e1", Code: "edge_type_mismatch", Param: "event,participant"}, `{"param":"event,participant"}`},
		{"range", blueprint.FieldError{Field: "nodes/c/config/expr", Code: "expr_unknown_field", From: ip(3), To: ip(7), Param: "mony"}, `{"from":3,"to":7,"param":"mony"}`},
		{"zero from", blueprint.FieldError{Field: "nodes/c/config/expr", Code: "expr_syntax", From: ip(0), To: ip(0)}, `{"from":0,"to":0}`},
		{"detail", blueprint.FieldError{Field: "nodes/c/config/expr", Code: "expr_other", From: ip(1), To: ip(2), Detail: "boom"}, `{"from":1,"to":2,"detail":"boom"}`},
	}
	for _, c := range cases {
		err := mapErr(&blueprint.OpError{Reason: blueprint.ReasonGraphInvalid, Fields: []blueprint.FieldError{c.in}})
		var m *huma.ErrorModel
		if !errors.As(err, &m) || len(m.Errors) != 1 {
			t.Fatalf("%s: %v", c.name, err)
		}
		d := m.Errors[0]
		if d.Location != c.in.Field || d.Message != c.in.Code {
			t.Fatalf("%s: %+v", c.name, d)
		}
		if c.want == "" {
			if d.Value != nil {
				t.Fatalf("%s: value = %+v", c.name, d.Value)
			}
			continue
		}
		b, _ := json.Marshal(d.Value)
		if string(b) != c.want {
			t.Fatalf("%s: value = %s, want %s", c.name, b, c.want)
		}
	}
}

func TestMapErrRetentionAndRecordsOpError(t *testing.T) {
	cases := []struct {
		name string
		in   error
		locs []string
		msgs []string
	}{
		{"retention", &retention.OpError{Reason: retention.ReasonInvalidInput, Fields: []retention.FieldError{{Field: "records", Code: "out_of_range"}, {Field: "usage_days", Code: "out_of_range"}}},
			[]string{"body.records", "body.usage_days"}, []string{"out_of_range", "out_of_range"}},
		{"records", &records.OpError{Reason: records.ReasonInvalidInput, Fields: []records.FieldError{{Field: "max_id", Code: "required"}}},
			[]string{"body.max_id"}, []string{"required"}},
	}
	for _, c := range cases {
		err := mapErr(fmt.Errorf("wrapped: %w", c.in))
		var hw huma.HeadersError
		if !errors.As(err, &hw) || hw.GetHeaders().Get("X-Madoumaki-Reason") != "invalid_input" {
			t.Fatalf("%s: headers %v", c.name, err)
		}
		var m *huma.ErrorModel
		if !errors.As(err, &m) || m.Status != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %v", c.name, err)
		}
		var locs, msgs []string
		for _, d := range m.Errors {
			locs = append(locs, d.Location)
			msgs = append(msgs, d.Message)
		}
		if !reflect.DeepEqual(locs, c.locs) || !reflect.DeepEqual(msgs, c.msgs) {
			t.Fatalf("%s: errors %+v", c.name, m.Errors)
		}
	}
}

func TestMapErrGroupKV(t *testing.T) {
	cases := []struct {
		in     error
		status int
		reason string
		loc    string
	}{
		{&groupkv.Error{Reason: groupkv.ReasonFull}, 409, "group_kv_full", ""},
		{&groupkv.Error{Reason: groupkv.ReasonExists}, 409, "group_kv_exists", ""},
		{&groupkv.Error{Reason: groupkv.ReasonWrongType}, 409, "kv_wrong_type", ""},
		{&groupkv.Error{Reason: groupkv.ReasonUnavailable}, 503, "group_kv_unavailable", ""},
		{&groupkv.Error{Reason: groupkv.ReasonStorage}, 503, "", ""},
		{&groupkv.RateLimitedError{RetryAfter: 1500 * time.Millisecond}, 429, "group_kv_rate_limited", ""},
		{&groupkv.InputError{Fields: []groupkv.FieldError{{Field: "value", Code: "too_large"}}}, 422, "invalid_input", "body.value"},
		{&groupkv.SettingsError{Fields: []groupkv.FieldError{{Field: "rate", Code: "rate_burst_mismatch"}}}, 422, "invalid_input", "body.rate"},
	}
	for _, c := range cases {
		err := mapErr(fmt.Errorf("w: %w", c.in))
		var m *huma.ErrorModel
		if !errors.As(err, &m) || m.Status != c.status {
			t.Fatalf("%v: %v", c.in, err)
		}
		got := ""
		if hw, ok := errors.AsType[huma.HeadersError](err); ok {
			got = hw.GetHeaders().Get("X-Madoumaki-Reason")
			if c.status == 429 && hw.GetHeaders().Get("Retry-After") != "2" {
				t.Fatalf("%v: Retry-After %q", c.in, hw.GetHeaders().Get("Retry-After"))
			}
		}
		if got != c.reason {
			t.Fatalf("%v: reason %q", c.in, got)
		}
		if c.loc != "" && (len(m.Errors) != 1 || m.Errors[0].Location != c.loc) {
			t.Fatalf("%v: %+v", c.in, m.Errors)
		}
	}
	err := groupKVErr(&groupkv.InputError{Fields: []groupkv.FieldError{{Field: "name", Code: "required"}}}, "query")
	var m *huma.ErrorModel
	if !errors.As(err, &m) || len(m.Errors) != 1 || m.Errors[0].Location != "query.name" {
		t.Fatalf("query location %v", err)
	}
}
