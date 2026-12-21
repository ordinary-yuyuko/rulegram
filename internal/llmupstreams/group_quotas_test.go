package llmupstreams

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func TestGroupQuotas(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	cid, _ := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), "k")
	b := e.group(t, -200)
	a := e.group(t, -100)
	if err := e.db.Model(&store.Group{}).Where("id = ?", a).Update("title", "a").Error; err != nil {
		t.Fatal(err)
	}
	if err := e.db.Model(&store.Group{}).Where("id = ?", b).Update("title", "b").Error; err != nil {
		t.Fatal(err)
	}

	v, err := e.svc.SetGroupQuota(ctx, 7, cid, b, calls(5))
	if err != nil || v.GroupID != b || v.GroupTitle != "b" || !reflect.DeepEqual(v.Quota, calls(5)) || v.UpdatedBy.TelegramID != 7 || v.UpdatedAt.IsZero() {
		t.Fatalf("set: %+v %v", v, err)
	}
	v, err = e.svc.SetGroupQuota(ctx, 1, cid, b, QuotaSettings{Unit: ptr(QuotaUnitTokens), Period: ptr(QuotaPeriodMonth), Limit: ptr[int64](0)})
	if err != nil || !reflect.DeepEqual(v.Quota, QuotaSettings{Limit: ptr[int64](0)}) {
		t.Fatalf("zero: %+v %v", v, err)
	}
	v, err = e.svc.SetGroupQuota(ctx, 1, cid, a, QuotaSettings{Unit: ptr(QuotaUnitTokens), Period: ptr(QuotaPeriodMonth)})
	if err != nil || !reflect.DeepEqual(v.Quota, QuotaSettings{}) {
		t.Fatalf("unlimited: %+v %v", v, err)
	}
	l, err := e.svc.ListGroupQuotas(ctx, cid)
	if err != nil || len(l) != 2 || l[0].GroupID != a || l[1].GroupID != b || l[1].Quota.Limit == nil || *l[1].Quota.Limit != 0 {
		t.Fatalf("list: %+v %v", l, err)
	}
	if err := e.svc.DeleteGroupQuota(ctx, cid, a); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteGroupQuota(ctx, cid, a); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
	if l, _ := e.svc.ListGroupQuotas(ctx, cid); len(l) != 1 {
		t.Fatalf("after delete: %+v", l)
	}

	for _, tc := range []struct {
		q      QuotaSettings
		fields []FieldError
	}{
		{QuotaSettings{Limit: ptr[int64](5)}, []FieldError{{"unit", CodeRequired}, {"period", CodeRequired}}},
		{QuotaSettings{Unit: ptr(QuotaUnitCalls), Limit: ptr[int64](5)}, []FieldError{{"period", CodeRequired}}},
		{QuotaSettings{Unit: ptr("bytes"), Period: ptr("day"), Limit: ptr[int64](5)}, []FieldError{{"unit", CodeNotSupported}, {"period", CodeNotSupported}}},
		{QuotaSettings{Unit: ptr(QuotaUnitCalls), Period: ptr(QuotaPeriodWeek), Limit: ptr[int64](-1)}, []FieldError{{"limit", CodeOutOfRange}}},
		{QuotaSettings{Unit: ptr(QuotaUnitCalls), Period: ptr(QuotaPeriodWeek), Limit: ptr[int64](1e15 + 1)}, []FieldError{{"limit", CodeOutOfRange}}},
		{tokensIn(QuotaPeriodWeek, 0, -1, 1e15+1), []FieldError{{"input_tokens", CodeOutOfRange}, {"cache_tokens", CodeOutOfRange}}},
		{tokensIn(QuotaPeriodWeek, -2, -1, -1), []FieldError{{"input_tokens", CodeOutOfRange}}},
		{tokensIn(QuotaPeriodWeek, -1, -1, -1), []FieldError{{"", CodeAllUnlimited}}},
		{QuotaSettings{Unit: ptr(QuotaUnitTokens), Period: ptr(QuotaPeriodWeek), InputTokens: ptr[int64](5)}, []FieldError{{"output_tokens", CodeRequired}, {"cache_tokens", CodeRequired}}},
	} {
		_, err := e.svc.SetGroupQuota(ctx, 1, cid, a, tc.q)
		if op := wantOp(t, err, ReasonInvalidInput); !reflect.DeepEqual(op.Fields, tc.fields) {
			t.Errorf("%+v: fields %+v", tc.q, op.Fields)
		}
	}
	if _, err := e.svc.SetGroupQuota(ctx, 1, cid, a, calls(1e15)); err != nil {
		t.Fatal(err)
	}
	tq := tokensIn(QuotaPeriodMonth, 1, -1, 1e15)
	v, err = e.svc.SetGroupQuota(ctx, 1, cid, a, tq)
	if err != nil || !reflect.DeepEqual(v.Quota, tq) {
		t.Fatalf("tokens: %+v %v", v, err)
	}
	if _, err := e.svc.SetGroupQuota(ctx, 1, 999999, a, calls(1)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing upstream: %v", err)
	}
	if _, err := e.svc.SetGroupQuota(ctx, 1, cid, 999999, calls(1)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing group: %v", err)
	}
	if _, err := e.svc.ListGroupQuotas(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("list missing upstream: %v", err)
	}
}

func TestDefaultQuotaChangeKeepsExceptions(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	cid, _ := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), "k")
	gid := e.group(t, -100)
	e.setDefaultQuota(t, cid, calls(3))
	e.setGroupQuota(t, cid, gid, calls(5))
	var before []store.LLMUpstreamGroupQuota
	e.db.Find(&before)
	for _, q := range []QuotaSettings{tokens(100), {}} {
		v, err := e.svc.UpdateLLMUpstream(ctx, 1, cid, UpdateLLMUpstreamInput{Quota: &q})
		if err != nil || !reflect.DeepEqual(v.Quota, q) {
			t.Fatalf("update: %+v %v", v, err)
		}
	}
	var after []store.LLMUpstreamGroupQuota
	e.db.Find(&after)
	if len(after) != 1 || !reflect.DeepEqual(after[0].QuotaLimit, before[0].QuotaLimit) || *after[0].QuotaUnit != QuotaUnitCalls || !after[0].UpdatedAt.Equal(before[0].UpdatedAt) {
		t.Fatalf("exceptions changed: %+v -> %+v", before, after)
	}
}

func TestGroupQuotasOfGroup(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	c1, _ := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), "k")
	c2, _ := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), "k")
	g := e.group(t, -300)
	if _, err := e.svc.SetGroupQuota(ctx, 7, c2, g, calls(5)); err != nil {
		t.Fatal(err)
	}
	l, err := e.svc.GroupQuotasOfGroup(ctx, g)
	if err != nil || len(l) != 2 || l[0].LLMUpstreamID != c1 || l[1].LLMUpstreamID != c2 {
		t.Fatalf("list: %+v %v", l, err)
	}
	if l[0].Exception != nil || l[0].LLMUpstreamName == "" {
		t.Fatalf("no exception: %+v", l[0])
	}
	if ex := l[1].Exception; ex == nil || ex.GroupID != g || !reflect.DeepEqual(ex.Quota, calls(5)) || ex.UpdatedBy.TelegramID != 7 {
		t.Fatalf("exception: %+v", l[1].Exception)
	}
	if _, err := e.svc.GroupQuotasOfGroup(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing group: %v", err)
	}
}
