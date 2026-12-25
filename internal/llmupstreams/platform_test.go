package llmupstreams

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/secrets"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const rootID = 999

//go:fix inline
func ptr[T any](v T) *T { return new(v) }

func wantOp(t *testing.T, err error, reason string) *OpError {
	t.Helper()
	var op *OpError
	if !errors.As(err, &op) || op.Reason != reason {
		t.Fatalf("err = %v, want OpError %s", err, reason)
	}
	return op
}

func (e *testEnv) row(t *testing.T, id int64) *store.LLMUpstream {
	t.Helper()
	c, err := store.GetLLMUpstream(context.Background(), e.db, id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (e *testEnv) mkLLMUpstream(t *testing.T, name, protocol, baseURL string, key *string) *LLMUpstreamView {
	t.Helper()
	v, err := e.svc.CreateLLMUpstream(context.Background(), rootID, CreateLLMUpstreamInput{Name: name, Protocol: protocol, BaseURL: baseURL, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCreateLLMUpstream(t *testing.T) {
	e := newTestService(t)
	ctx := context.Background()
	v := e.mkLLMUpstream(t, " DeepSeek ", store.ProtocolOpenAI, "https://API.deepseek.com/", new("  sk-0123456789abcd  "))
	if v.Name != "DeepSeek" || v.BaseURL != "https://api.deepseek.com" || !v.Enabled || !v.HasKey || v.KeyLast4 == nil || *v.KeyLast4 != "abcd" || v.PresetCount != 0 || len(v.Presets) != 0 {
		t.Fatalf("view = %+v", v)
	}
	if v.CreatedBy.TelegramID != rootID || v.CreatedBy.DisplayName != nil {
		t.Fatalf("created_by = %+v", v.CreatedBy)
	}
	if r := e.row(t, v.ID); r.Rev != 0 {
		t.Fatalf("rev = %d", r.Rev)
	}

	_, err := e.svc.CreateLLMUpstream(ctx, rootID, CreateLLMUpstreamInput{Name: "DeepSeek", Protocol: store.ProtocolJev, BaseURL: "https://x.com"})
	wantOp(t, err, ReasonNameTaken)

	_, err = e.svc.CreateLLMUpstream(ctx, rootID, CreateLLMUpstreamInput{Name: "", Protocol: "openai", BaseURL: "ftp://x", Key: new("sk-SECRET bad")})
	op := wantOp(t, err, ReasonInvalidInput)
	want := []FieldError{{"name", CodeRequired}, {"protocol", CodeNotSupported}, {"base_url", CodeInvalidURL}, {"key", CodeInvalidChars}}
	if !reflect.DeepEqual(op.Fields, want) {
		t.Fatalf("fields = %+v", op.Fields)
	}
	if strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("error leaks key: %v", err)
	}

	list, err := e.svc.ListLLMUpstreams(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
}

func TestRenameNameTaken(t *testing.T) {
	e := newTestService(t)
	e.mkLLMUpstream(t, "a", store.ProtocolJev, "https://a.com", nil)
	b := e.mkLLMUpstream(t, "b", store.ProtocolJev, "https://b.com", nil)
	_, err := e.svc.UpdateLLMUpstream(context.Background(), rootID, b.ID, UpdateLLMUpstreamInput{Name: new("a")})
	wantOp(t, err, ReasonNameTaken)
	if r := e.row(t, b.ID); r.Name != "b" || r.Rev != 0 {
		t.Fatalf("row changed: %+v", r)
	}
}

func TestKeyOwnerAndLast4(t *testing.T) {
	e := newTestService(t)
	const k = "sk-abcdefgh1234"
	v := e.mkLLMUpstream(t, "c", store.ProtocolOpenAI, "https://a.com", new(k))
	r := e.row(t, v.ID)
	pt, err := e.key.Open(secrets.LLMUpstreamOwner(v.ID), r.KeyCiphertext)
	if err != nil || string(pt) != k {
		t.Fatalf("open = %q, %v", pt, err)
	}
	if _, err := e.key.Open(secrets.LLMUpstreamOwner(v.ID+1), r.KeyCiphertext); err == nil {
		t.Fatal("ciphertext opened under another owner")
	}
	if strings.Contains(string(r.KeyCiphertext), k) {
		t.Fatal("plaintext stored")
	}

	cases := []struct {
		key  string
		want *string
	}{
		{"sk-12345678", nil},
		{"sk-123456789", new("6789")},
		{"  sk-12345678  ", nil},
	}
	for _, c := range cases {
		got, err := e.svc.UpdateLLMUpstream(context.Background(), rootID, v.ID, UpdateLLMUpstreamInput{Key: new(c.key)})
		if err != nil {
			t.Fatal(err)
		}
		if !got.HasKey || !reflect.DeepEqual(got.KeyLast4, c.want) {
			t.Fatalf("key %q: has=%v last4=%v", c.key, got.HasKey, got.KeyLast4)
		}
	}

	_, err = e.svc.UpdateLLMUpstream(context.Background(), rootID, v.ID, UpdateLLMUpstreamInput{Key: new("  ")})
	op := wantOp(t, err, ReasonInvalidInput)
	if !reflect.DeepEqual(op.Fields, []FieldError{{"key", CodeRequired}}) {
		t.Fatalf("fields = %+v", op.Fields)
	}
}

func TestHostChange(t *testing.T) {
	ctx := context.Background()
	const k = "sk-original-key-0001"

	t.Run("key unconfirmed", func(t *testing.T) {
		e := newTestService(t)
		v := e.mkLLMUpstream(t, "c", store.ProtocolOpenAI, "https://a.com/v1", new(k))
		before := e.row(t, v.ID)
		_, err := e.svc.UpdateLLMUpstream(ctx, rootID, v.ID, UpdateLLMUpstreamInput{Name: new("renamed"), BaseURL: new("https://b.com/v1")})
		wantOp(t, err, ReasonKeyWillBeCleared)
		if strings.Contains(err.Error(), k) {
			t.Fatal("error leaks key")
		}
		if after := e.row(t, v.ID); !reflect.DeepEqual(before, after) {
			t.Fatalf("row changed:\n%+v\n%+v", before, after)
		}
	})

	t.Run("key confirmed clears", func(t *testing.T) {
		e := newTestService(t)
		v := e.mkLLMUpstream(t, "c", store.ProtocolOpenAI, "https://a.com/v1", new(k))
		got, err := e.svc.UpdateLLMUpstream(ctx, rootID, v.ID, UpdateLLMUpstreamInput{BaseURL: new("https://a.com:8443/v1"), ConfirmClearKey: true})
		if err != nil {
			t.Fatal(err)
		}
		r := e.row(t, v.ID)
		if got.HasKey || got.KeyLast4 != nil || r.KeyCiphertext != nil || r.KeyLast4 != nil || r.BaseURL != "https://a.com:8443/v1" {
			t.Fatalf("view=%+v row=%+v", got, r)
		}
	})

	t.Run("key confirmed with new key", func(t *testing.T) {
		e := newTestService(t)
		v := e.mkLLMUpstream(t, "c", store.ProtocolOpenAI, "https://a.com/v1", new(k))
		const nk = "sk-brand-new-key-9999"
		got, err := e.svc.UpdateLLMUpstream(ctx, rootID, v.ID, UpdateLLMUpstreamInput{BaseURL: new("http://a.com/v1"), Key: new(nk), ConfirmClearKey: true})
		if err != nil {
			t.Fatal(err)
		}
		pt, err := e.key.Open(secrets.LLMUpstreamOwner(v.ID), e.row(t, v.ID).KeyCiphertext)
		if err != nil || string(pt) != nk || *got.KeyLast4 != "9999" {
			t.Fatalf("pt=%q err=%v last4=%v", pt, err, got.KeyLast4)
		}
	})

	t.Run("path only keeps key", func(t *testing.T) {
		e := newTestService(t)
		v := e.mkLLMUpstream(t, "c", store.ProtocolOpenAI, "https://a.com/v1", new(k))
		before := e.row(t, v.ID)
		if _, err := e.svc.UpdateLLMUpstream(ctx, rootID, v.ID, UpdateLLMUpstreamInput{BaseURL: new("https://A.com:443/v2")}); err != nil {
			t.Fatal(err)
		}
		after := e.row(t, v.ID)
		if !reflect.DeepEqual(before.KeyCiphertext, after.KeyCiphertext) || after.BaseURL != "https://a.com:443/v2" {
			t.Fatalf("after = %+v", after)
		}
	})

	t.Run("no key no confirm needed", func(t *testing.T) {
		e := newTestService(t)
		v := e.mkLLMUpstream(t, "c", store.ProtocolOpenAI, "https://a.com/v1", nil)
		if _, err := e.svc.UpdateLLMUpstream(ctx, rootID, v.ID, UpdateLLMUpstreamInput{BaseURL: new("https://b.com")}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestRevBumps(t *testing.T) {
	e := newTestService(t)
	ctx := context.Background()
	v := e.mkLLMUpstream(t, "c", store.ProtocolOpenAI, "https://a.com", nil)
	var presetID int64
	steps := []struct {
		name string
		do   func() error
	}{
		{"rename", func() error {
			_, err := e.svc.UpdateLLMUpstream(ctx, rootID, v.ID, UpdateLLMUpstreamInput{Name: new("d")})
			return err
		}},
		{"disable", func() error {
			_, err := e.svc.UpdateLLMUpstream(ctx, rootID, v.ID, UpdateLLMUpstreamInput{Enabled: new(false)})
			return err
		}},
		{"base url", func() error {
			_, err := e.svc.UpdateLLMUpstream(ctx, rootID, v.ID, UpdateLLMUpstreamInput{BaseURL: new("https://a.com/v1")})
			return err
		}},
		{"set key", func() error {
			_, err := e.svc.UpdateLLMUpstream(ctx, rootID, v.ID, UpdateLLMUpstreamInput{Key: new("sk-0000000000000")})
			return err
		}},
		{"delete key", func() error { return e.svc.DeleteLLMUpstreamKey(ctx, rootID, v.ID) }},
		{"delete absent key", func() error { return e.svc.DeleteLLMUpstreamKey(ctx, rootID, v.ID) }},
		{"create preset", func() error {
			p, err := e.svc.CreatePreset(ctx, rootID, v.ID, CreatePresetInput{DisplayName: "p", ModelID: "m"})
			if p != nil {
				presetID = p.ID
			}
			return err
		}},
		{"update preset", func() error {
			_, err := e.svc.UpdatePreset(ctx, rootID, v.ID, presetID, UpdatePresetInput{ExtraParams: new(`{"temperature":1}`)})
			return err
		}},
		{"delete preset", func() error { return e.svc.DeletePreset(ctx, rootID, v.ID, presetID) }},
	}
	for i, s := range steps {
		if err := s.do(); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		if r := e.row(t, v.ID); r.Rev != int64(i+1) {
			t.Fatalf("%s: rev = %d, want %d", s.name, r.Rev, i+1)
		}
	}

	_, err := e.svc.UpdateLLMUpstream(ctx, rootID, v.ID, UpdateLLMUpstreamInput{Name: new("")})
	wantOp(t, err, ReasonInvalidInput)
	_, err = e.svc.CreatePreset(ctx, rootID, v.ID, CreatePresetInput{DisplayName: "", ModelID: "m"})
	wantOp(t, err, ReasonInvalidInput)
	if r := e.row(t, v.ID); r.Rev != int64(len(steps)) {
		t.Fatalf("rejected edits bumped rev: %d", r.Rev)
	}
	if err := e.svc.DeleteLLMUpstreamKey(ctx, rootID, v.ID+100); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing LLM upstream: %v", err)
	}
}

func TestPresets(t *testing.T) {
	e := newTestService(t)
	ctx := context.Background()
	oa := e.mkLLMUpstream(t, "oa", store.ProtocolOpenAI, "https://a.com", nil)

	p, err := e.svc.CreatePreset(ctx, rootID, oa.ID, CreatePresetInput{DisplayName: " low ", ModelID: " deepseek-chat ", ExtraParams: new(`{ "reasoning_effort" : "low", "n": 1.0 }`)})
	if err != nil {
		t.Fatal(err)
	}
	if p.DisplayName != "low" || p.ModelID != "deepseek-chat" || p.ExtraParams != `{"reasoning_effort":"low","n":1.0}` {
		t.Fatalf("preset = %+v", p)
	}
	q, err := e.svc.CreatePreset(ctx, rootID, oa.ID, CreatePresetInput{DisplayName: "plain", ModelID: "deepseek-chat"})
	if err != nil || q.ExtraParams != "{}" {
		t.Fatalf("plain = %+v, %v", q, err)
	}
	_, err = e.svc.CreatePreset(ctx, rootID, oa.ID, CreatePresetInput{DisplayName: "low", ModelID: "x"})
	wantOp(t, err, ReasonNameTaken)
	_, err = e.svc.UpdatePreset(ctx, rootID, oa.ID, q.ID, UpdatePresetInput{DisplayName: new("low")})
	wantOp(t, err, ReasonNameTaken)

	d, err := e.svc.GetLLMUpstream(ctx, oa.ID)
	if err != nil || d.PresetCount != 2 || len(d.Presets) != 2 || d.Presets[0].ID != p.ID {
		t.Fatalf("detail = %+v, %v", d, err)
	}

	other := e.mkLLMUpstream(t, "other", store.ProtocolOpenAI, "https://b.com", nil)
	if _, err := e.svc.UpdatePreset(ctx, rootID, other.ID, p.ID, UpdatePresetInput{ModelID: new("y")}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("foreign preset update: %v", err)
	}
	if err := e.svc.DeletePreset(ctx, rootID, other.ID, p.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("foreign preset delete: %v", err)
	}

	cases := []struct {
		params string
		want   []FieldError
	}{
		{`[1]`, []FieldError{{"extra_params", CodeNotObject}}},
		{`{"a":` + strings.Repeat(" ", 10) + `"` + strings.Repeat("x", 17000) + `"}`, []FieldError{{"extra_params", CodeTooLarge}}},
		{`{"model":"x","tools":[],"stream":true}`, []FieldError{{"extra_params.model", CodeProtectedField}, {"extra_params.tools", CodeProtectedField}, {"extra_params.stream", CodeProtectedField}}},
	}
	for _, c := range cases {
		_, err := e.svc.CreatePreset(ctx, rootID, oa.ID, CreatePresetInput{DisplayName: "z", ModelID: "m", ExtraParams: new(c.params)})
		op := wantOp(t, err, ReasonInvalidInput)
		if !reflect.DeepEqual(op.Fields, c.want) {
			t.Fatalf("params %.40q: fields = %+v", c.params, op.Fields)
		}
	}
	_, err = e.svc.UpdatePreset(ctx, rootID, oa.ID, p.ID, UpdatePresetInput{ExtraParams: new(`{"response_format":{}}`)})
	op := wantOp(t, err, ReasonInvalidInput)
	if !reflect.DeepEqual(op.Fields, []FieldError{{"extra_params.response_format", CodeProtectedField}}) {
		t.Fatalf("fields = %+v", op.Fields)
	}

	an := e.mkLLMUpstream(t, "an", store.ProtocolAnthropic, "https://c.com", nil)
	_, err = e.svc.CreatePreset(ctx, rootID, an.ID, CreatePresetInput{DisplayName: "z", ModelID: "m", ExtraParams: new(`{"system":"s","output_config":{"format":{}}}`)})
	op = wantOp(t, err, ReasonInvalidInput)
	if !reflect.DeepEqual(op.Fields, []FieldError{{"extra_params.system", CodeProtectedField}, {"extra_params.output_config.format", CodeProtectedField}}) {
		t.Fatalf("fields = %+v", op.Fields)
	}
	if _, err := e.svc.CreatePreset(ctx, rootID, an.ID, CreatePresetInput{DisplayName: "z", ModelID: "m", ExtraParams: new(`{"output_config":{"effort":"low"}}`)}); err != nil {
		t.Fatal(err)
	}

	jev := e.mkLLMUpstream(t, "jev", store.ProtocolJev, "https://d.com", nil)
	_, err = e.svc.CreatePreset(ctx, rootID, jev.ID, CreatePresetInput{DisplayName: "z", ModelID: "m", ExtraParams: new(`{"temperature":1}`)})
	op = wantOp(t, err, ReasonInvalidInput)
	if !reflect.DeepEqual(op.Fields, []FieldError{{"extra_params", CodeNotSupported}}) {
		t.Fatalf("fields = %+v", op.Fields)
	}
	jp, err := e.svc.CreatePreset(ctx, rootID, jev.ID, CreatePresetInput{DisplayName: "z", ModelID: "m", ExtraParams: new(" { } ")})
	if err != nil || jp.ExtraParams != "{}" {
		t.Fatalf("jev empty params = %+v, %v", jp, err)
	}

	_, err = e.svc.CreatePreset(ctx, rootID, oa.ID, CreatePresetInput{DisplayName: "", ModelID: strings.Repeat("m", 201)})
	op = wantOp(t, err, ReasonInvalidInput)
	if !reflect.DeepEqual(op.Fields, []FieldError{{"display_name", CodeRequired}, {"model_id", CodeTooLong}}) {
		t.Fatalf("fields = %+v", op.Fields)
	}
	if _, err := e.svc.CreatePreset(ctx, rootID, oa.ID+1000, CreatePresetInput{DisplayName: "z", ModelID: "m"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing LLM upstream: %v", err)
	}
}

func retryDefaults(o *Options) {
	o.Defaults = Effective{Timeout: 30 * time.Second, MaxRetries: 2, Backoff: time.Second}
	o.TaskTimeout = 120 * time.Second
}

func TestLLMUpstreamRetry(t *testing.T) {
	e := newTestService(t, retryDefaults)
	ctx := context.Background()
	def := e.svc.o.Defaults

	v := e.mkLLMUpstream(t, "plain", store.ProtocolOpenAI, "https://a.com", nil)
	if v.Retry != (RetrySettings{}) || v.Effective != def || len(v.Warnings) != 0 {
		t.Fatalf("default view = %+v", v)
	}

	v, err := e.svc.CreateLLMUpstream(ctx, rootID, CreateLLMUpstreamInput{
		Name: "own", Protocol: store.ProtocolOpenAI, BaseURL: "https://b.com",
		Retry: &RetrySettings{TimeoutMS: new(int64(5000)), MaxRetries: new(0)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if *v.Retry.TimeoutMS != 5000 || *v.Retry.MaxRetries != 0 || v.Retry.RetryBackoffMS != nil ||
		v.Effective != (Effective{Timeout: 5 * time.Second, MaxRetries: 0, Backoff: time.Second}) {
		t.Fatalf("own view = %+v", v)
	}
	r := e.row(t, v.ID)
	if r.TimeoutMS == nil || *r.TimeoutMS != 5000 || r.MaxRetries == nil || *r.MaxRetries != 0 || r.RetryBackoffMS != nil {
		t.Fatalf("row = %+v", r)
	}

	v, err = e.svc.UpdateLLMUpstream(ctx, rootID, v.ID, UpdateLLMUpstreamInput{Name: new("own2")})
	if err != nil || v.Retry.TimeoutMS == nil || *v.Retry.TimeoutMS != 5000 {
		t.Fatalf("retry not kept: %+v %v", v, err)
	}
	rev := e.row(t, v.ID).Rev

	v, err = e.svc.UpdateLLMUpstream(ctx, rootID, v.ID, UpdateLLMUpstreamInput{Retry: &RetrySettings{TimeoutMS: new(int64(60000)), MaxRetries: new(2)}})
	if err != nil {
		t.Fatal(err)
	}
	if v.Name != "own2" || v.Retry.RetryBackoffMS != nil || !reflect.DeepEqual(v.Warnings, []string{WarningRetriesExceedTaskTimeout}) {
		t.Fatalf("warn view = %+v", v)
	}
	if e.row(t, v.ID).Rev != rev+1 {
		t.Fatal("retry change did not bump rev")
	}
	got, err := e.svc.GetLLMUpstream(ctx, v.ID)
	if err != nil || !reflect.DeepEqual(got.Warnings, []string{WarningRetriesExceedTaskTimeout}) {
		t.Fatalf("get warnings = %+v %v", got, err)
	}
	list, err := e.svc.ListLLMUpstreams(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range list {
		want := def
		var warn []string
		if l.ID == v.ID {
			want = Effective{Timeout: 60 * time.Second, MaxRetries: 2, Backoff: time.Second}
			warn = []string{WarningRetriesExceedTaskTimeout}
		}
		if l.Effective != want || len(l.Warnings) != len(warn) {
			t.Fatalf("list item = %+v", l)
		}
	}

	v, err = e.svc.UpdateLLMUpstream(ctx, rootID, v.ID, UpdateLLMUpstreamInput{Retry: &RetrySettings{}})
	if err != nil || v.Retry != (RetrySettings{}) || v.Effective != def || len(v.Warnings) != 0 {
		t.Fatalf("cleared view = %+v %v", v, err)
	}

	rev = e.row(t, v.ID).Rev
	_, err = e.svc.UpdateLLMUpstream(ctx, rootID, v.ID, UpdateLLMUpstreamInput{Retry: &RetrySettings{TimeoutMS: new(int64(999)), MaxRetries: new(6), RetryBackoffMS: new(int64(30001))}})
	op := wantOp(t, err, ReasonInvalidInput)
	want := []FieldError{{"retry.timeout_ms", CodeOutOfRange}, {"retry.max_retries", CodeOutOfRange}, {"retry.retry_backoff_ms", CodeOutOfRange}}
	if !reflect.DeepEqual(op.Fields, want) || e.row(t, v.ID).Rev != rev {
		t.Fatalf("fields = %+v", op.Fields)
	}
	_, err = e.svc.CreateLLMUpstream(ctx, rootID, CreateLLMUpstreamInput{Name: "bad", Protocol: store.ProtocolOpenAI, BaseURL: "https://c.com", Retry: &RetrySettings{RetryBackoffMS: new(int64(99))}})
	op = wantOp(t, err, ReasonInvalidInput)
	if !reflect.DeepEqual(op.Fields, []FieldError{{"retry.retry_backoff_ms", CodeOutOfRange}}) {
		t.Fatalf("create fields = %+v", op.Fields)
	}
}

func TestLLMUpstreamQuota(t *testing.T) {
	e := newTestService(t)
	ctx := context.Background()
	v := e.mkLLMUpstream(t, "plain", store.ProtocolOpenAI, "https://a.com", nil)
	if !reflect.DeepEqual(v.Quota, QuotaSettings{}) {
		t.Fatalf("default = %+v", v.Quota)
	}
	q := QuotaSettings{Unit: new(QuotaUnitCalls), Period: new(QuotaPeriodWeek), Limit: new(int64(0))}
	v, err := e.svc.CreateLLMUpstream(ctx, rootID, CreateLLMUpstreamInput{Name: "q", Protocol: store.ProtocolOpenAI, BaseURL: "https://b.com", Quota: &q})
	if err != nil || !reflect.DeepEqual(v.Quota, q) {
		t.Fatalf("create = %+v %v", v, err)
	}
	r := e.row(t, v.ID)
	if *r.QuotaUnit != QuotaUnitCalls || *r.QuotaPeriod != QuotaPeriodWeek || *r.QuotaLimit != 0 {
		t.Fatalf("row = %+v", r)
	}
	v, err = e.svc.UpdateLLMUpstream(ctx, rootID, v.ID, UpdateLLMUpstreamInput{Name: new("q2")})
	if err != nil || !reflect.DeepEqual(v.Quota, q) {
		t.Fatalf("not kept = %+v %v", v, err)
	}
	v, err = e.svc.UpdateLLMUpstream(ctx, rootID, v.ID, UpdateLLMUpstreamInput{Quota: &QuotaSettings{Period: new(QuotaPeriodMonth), Limit: new(int64(9))}})
	if err != nil || !reflect.DeepEqual(v.Quota, QuotaSettings{}) {
		t.Fatalf("unlimited = %+v %v", v, err)
	}
	if r := e.row(t, v.ID); r.QuotaUnit != nil || r.QuotaPeriod != nil || r.QuotaLimit != nil {
		t.Fatalf("row not cleared = %+v", r)
	}
	for _, tc := range []struct {
		q    QuotaSettings
		want []FieldError
	}{
		{QuotaSettings{Unit: new(QuotaUnitCalls)}, []FieldError{{"quota.period", CodeRequired}, {"quota.limit", CodeRequired}}},
		{QuotaSettings{Unit: new("x"), Period: new("y"), Limit: new(int64(1))}, []FieldError{{"quota.unit", CodeNotSupported}, {"quota.period", CodeNotSupported}}},
		{QuotaSettings{Unit: new(QuotaUnitCalls), Period: new(QuotaPeriodWeek), Limit: new(int64(-1))}, []FieldError{{"quota.limit", CodeOutOfRange}}},
		{QuotaSettings{Unit: new(QuotaUnitCalls), Period: new(QuotaPeriodWeek), Limit: new(int64(1e15 + 1))}, []FieldError{{"quota.limit", CodeOutOfRange}}},
		{QuotaSettings{Unit: new(QuotaUnitTokens), Period: new(QuotaPeriodWeek), Limit: new(int64(5))}, []FieldError{{"quota.input_tokens", CodeRequired}, {"quota.output_tokens", CodeRequired}, {"quota.cache_tokens", CodeRequired}}},
		{tokensIn(QuotaPeriodWeek, -2, 1e15+1, 0), []FieldError{{"quota.input_tokens", CodeOutOfRange}, {"quota.output_tokens", CodeOutOfRange}}},
		{tokensIn(QuotaPeriodWeek, -1, -1, -1), []FieldError{{"quota", CodeAllUnlimited}}},
	} {
		_, err := e.svc.UpdateLLMUpstream(ctx, rootID, v.ID, UpdateLLMUpstreamInput{Quota: &tc.q})
		if op := wantOp(t, err, ReasonInvalidInput); !reflect.DeepEqual(op.Fields, tc.want) {
			t.Errorf("%+v: %+v", tc.q, op.Fields)
		}
		_, err = e.svc.CreateLLMUpstream(ctx, rootID, CreateLLMUpstreamInput{Name: "bad", Protocol: store.ProtocolOpenAI, BaseURL: "https://c.com", Quota: &tc.q})
		wantOp(t, err, ReasonInvalidInput)
	}
}
