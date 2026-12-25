package llmupstreams

import (
	"context"
	"errors"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/store"
)

func TestDeleteTemplate(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	used, err := e.svc.CreateTemplate(ctx, 1, TemplateInput{Name: "used", Protocol: store.ProtocolOpenAI, BaseURL: "https://a.example.com/v1"})
	if err != nil {
		t.Fatal(err)
	}
	free, err := e.svc.CreateTemplate(ctx, 1, TemplateInput{Name: "free", Protocol: store.ProtocolOpenAI, BaseURL: "https://b.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	for i, gid := range []int64{e.group(t, -100), e.group(t, -200)} {
		gc := store.GroupLLMUpstream{GroupID: gid, TemplateID: &used.ID, Name: "gc" + string(rune('a'+i))}
		if err := store.CreateGroupLLMUpstream(ctx, e.db, &gc); err != nil {
			t.Fatal(err)
		}
	}

	err = e.svc.DeleteTemplate(ctx, 1, used.ID)
	var op *OpError
	if !errors.As(err, &op) || op.Reason != ReasonTemplateInUse {
		t.Fatalf("delete used: %v", err)
	}
	if _, err := store.GetTemplate(ctx, e.db, used.ID); err != nil {
		t.Fatalf("used template gone: %v", err)
	}
	rows, err := e.svc.ListTemplates(ctx)
	if err != nil || len(rows) != 2 || rows[0].GroupCount != 2 || rows[1].GroupCount != 0 {
		t.Fatalf("list: %+v %v", rows, err)
	}

	if err := e.svc.DeleteTemplate(ctx, 1, free.ID); err != nil {
		t.Fatalf("delete free: %v", err)
	}
	if _, err := store.GetTemplate(ctx, e.db, free.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("free template still there: %v", err)
	}
	if err := e.svc.DeleteTemplate(ctx, 1, free.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
}

func TestTemplateNameTaken(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	in := TemplateInput{Name: "dup", Protocol: store.ProtocolJev, BaseURL: "https://a.example.com"}
	if _, err := e.svc.CreateTemplate(ctx, 1, in); err != nil {
		t.Fatal(err)
	}
	var op *OpError
	if _, err := e.svc.CreateTemplate(ctx, 1, in); !errors.As(err, &op) || op.Reason != ReasonNameTaken {
		t.Fatalf("create dup: %v", err)
	}
	other, err := e.svc.CreateTemplate(ctx, 1, TemplateInput{Name: "other", Protocol: store.ProtocolJev, BaseURL: "https://a.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	name, off := "dup", false
	if _, err := e.svc.UpdateTemplate(ctx, 2, other.ID, TemplateUpdate{Name: &name}); !errors.As(err, &op) || op.Reason != ReasonNameTaken {
		t.Fatalf("rename dup: %v", err)
	}
	row, err := e.svc.UpdateTemplate(ctx, 2, other.ID, TemplateUpdate{Enabled: &off})
	if err != nil || row.Enabled || row.Name != "other" || row.UpdatedBy != 2 {
		t.Fatalf("disable: %+v %v", row, err)
	}
}

func TestGroupLLMUpstreamLimitSettings(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	s, err := e.svc.GetSettings(ctx)
	if err != nil || s.GroupLLMUpstreamLimit != store.DefaultGroupLLMUpstreamLimit || s.UpdatedBy != nil {
		t.Fatalf("default: %+v %v", s, err)
	}
	for _, n := range []int{0, 1001} {
		_, err := e.svc.SetSettings(ctx, 1, limitUpdate(n))
		var op *OpError
		if !errors.As(err, &op) || op.Reason != ReasonInvalidInput || len(op.Fields) != 1 ||
			op.Fields[0] != (FieldError{Field: "group_llm_upstream_limit", Code: CodeOutOfRange}) {
			t.Fatalf("limit %d: %v", n, err)
		}
	}
	for _, n := range []int{1, 1000} {
		if _, err := e.svc.SetSettings(ctx, 7, limitUpdate(n)); err != nil {
			t.Fatalf("limit %d: %v", n, err)
		}
		s, err := e.svc.GetSettings(ctx)
		if err != nil || s.GroupLLMUpstreamLimit != n || s.UpdatedBy == nil || *s.UpdatedBy != 7 {
			t.Fatalf("after set %d: %+v %v", n, s, err)
		}
	}
}

func limitUpdate(n int) SettingsUpdate { return SettingsUpdate{GroupLLMUpstreamLimit: &n} }
