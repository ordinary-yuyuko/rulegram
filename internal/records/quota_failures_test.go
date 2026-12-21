package records_test

import (
	"context"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
)

func TestMarkQuotaFailureTTL(t *testing.T) {
	ctx := context.Background()
	svc, mr, now := traceSvc(t)
	f := records.QuotaFailure{BlueprintID: 1, At: *now, NodeID: "n3", NodeName: "判断广告", LLMUpstreamID: 4, LLMUpstreamName: "平台 GPT", ResetAt: now.Add(2 * time.Hour)}
	if err := svc.MarkQuotaFailure(ctx, f); err != nil {
		t.Fatal(err)
	}
	if ttl := mr.TTL(kv.QuotaFailKey(1)); ttl != 2*time.Hour {
		t.Fatalf("ttl = %v", ttl)
	}
	f.BlueprintID, f.ResetAt = 2, now.Add(30*24*time.Hour)
	if err := svc.MarkQuotaFailure(ctx, f); err != nil {
		t.Fatal(err)
	}
	if ttl := mr.TTL(kv.QuotaFailKey(2)); ttl != 24*time.Hour {
		t.Fatalf("ttl = %v", ttl)
	}
	f.BlueprintID, f.ResetAt = 3, *now
	if err := svc.MarkQuotaFailure(ctx, f); err != nil {
		t.Fatal(err)
	}
	if mr.Exists(kv.QuotaFailKey(3)) {
		t.Fatal("past reset written")
	}
}

func TestQuotaFailures(t *testing.T) {
	ctx := context.Background()
	svc, mr, now := traceSvc(t)
	reset := now.Add(time.Hour).UTC()
	first := records.QuotaFailure{BlueprintID: 1, At: now.UTC(), NodeID: "n1", NodeName: "a", LLMUpstreamID: 4, LLMUpstreamName: "p", ResetAt: reset}
	second := first
	second.At, second.NodeID, second.NodeName = now.Add(time.Minute).UTC(), "n2", "b"
	for _, f := range []records.QuotaFailure{first, second} {
		if err := svc.MarkQuotaFailure(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	other := first
	other.BlueprintID = 5
	if err := svc.MarkQuotaFailure(ctx, other); err != nil {
		t.Fatal(err)
	}
	if err := mr.Set(kv.QuotaFailKey(6), "{bad"); err != nil {
		t.Fatal(err)
	}
	got, err := svc.QuotaFailures(ctx, []int64{1, 2, 5, 6})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	if got[0] != second || got[1] != other {
		t.Fatalf("got %+v", got)
	}
	raw, _ := mr.Get(kv.QuotaFailKey(5))
	want := `{"at":"` + first.At.Format(time.RFC3339Nano) + `","node_id":"n1","node_name":"a","llm_upstream_id":4,"llm_upstream_name":"p","reset_at":"` + reset.Format(time.RFC3339Nano) + `"}`
	if raw != want {
		t.Fatalf("raw = %s\nwant %s", raw, want)
	}
	if got, err := svc.QuotaFailures(ctx, nil); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v %v", got, err)
	}
}
