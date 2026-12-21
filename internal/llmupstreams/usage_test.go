package llmupstreams

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func TestRecordUsage(t *testing.T) {
	var logs bytes.Buffer
	e := newTestService(t, func(o *Options) { o.Log = slog.New(slog.NewTextHandler(&logs, nil)) })
	at := time.Date(2026, 12, 19, 3, 4, 5, 0, time.UTC)
	in, out, cache := int64(10), int64(0), int64(4)
	recs := []llmclient.RequestRecord{
		{Mode: "structured", At: at, Duration: 1500 * time.Millisecond, Status: 400, Outcome: llmclient.KindBadRequest},
		{Mode: "tool", At: at.Add(2 * time.Second), Duration: 20 * time.Millisecond, Status: 200, ResponseModel: "gpt-r", InputTokens: &in, OutputTokens: &out, CacheTokens: &cache, Outcome: "ok"},
		{Mode: "tool", At: at.Add(3 * time.Second), Duration: 7 * time.Millisecond, Outcome: "canceled"},
	}
	e.svc.recordUsage(42, LLMUpstreamRef{Kind: store.LLMUpstreamKindGroup, ID: 9}, "group", "my-model", "", "", recs)

	var got []store.UsageRecord
	if err := e.db.Order("id").Find(&got).Error; err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("rows: %d", len(got))
	}
	for i, r := range got {
		if r.GroupID != 42 || r.LLMUpstreamKind != "group" || r.LLMUpstreamID != 9 || r.KeyType != "group" || r.RequestedModel != "my-model" || r.TaskRef != nil || r.Source != "blueprint" || !r.At.Equal(recs[i].At) || r.Outcome != recs[i].Outcome || r.DurationMS != recs[i].Duration.Milliseconds() {
			t.Fatalf("row %d: %+v", i, r)
		}
	}
	if got[0].UpstreamStatus == nil || *got[0].UpstreamStatus != 400 || got[0].InputTokens != nil || got[0].OutputTokens != nil || got[0].CacheTokens != nil || got[0].ResponseModel != nil {
		t.Fatalf("row 0: %+v", got[0])
	}
	if got[1].ResponseModel == nil || *got[1].ResponseModel != "gpt-r" || got[1].InputTokens == nil || *got[1].InputTokens != 10 || got[1].OutputTokens == nil || *got[1].OutputTokens != 0 || got[1].CacheTokens == nil || *got[1].CacheTokens != 4 {
		t.Fatalf("row 1: %+v", got[1])
	}
	if got[2].UpstreamStatus != nil {
		t.Fatalf("row 2: %+v", got[2])
	}

	e.svc.recordUsage(42, LLMUpstreamRef{Kind: store.LLMUpstreamKindPlatform, ID: 1}, "platform", "m", "task-1", "dry_run", recs[:1])
	var tr store.UsageRecord
	if err := e.db.Order("id desc").First(&tr).Error; err != nil {
		t.Fatal(err)
	}
	if tr.TaskRef == nil || *tr.TaskRef != "task-1" || tr.Source != "dry_run" {
		t.Fatalf("task ref: %+v", tr)
	}
	if logs.Len() != 0 {
		t.Fatalf("unexpected logs: %s", logs.String())
	}
}

func TestRecordUsageDBFailureLogs(t *testing.T) {
	var logs bytes.Buffer
	e := newTestService(t, func(o *Options) { o.Log = slog.New(slog.NewTextHandler(&logs, nil)) })
	if err := e.db.Migrator().DropTable(&store.UsageRecord{}); err != nil {
		t.Fatal(err)
	}
	e.svc.recordUsage(42, LLMUpstreamRef{Kind: store.LLMUpstreamKindGroup, ID: 9}, "group", "m", "", "", []llmclient.RequestRecord{{At: time.Now(), Outcome: "ok"}})
	s := logs.String()
	if !strings.Contains(s, "level=ERROR") || !strings.Contains(s, "group=42") || !strings.Contains(s, "llm_upstream=9") {
		t.Fatalf("logs: %s", s)
	}
}
