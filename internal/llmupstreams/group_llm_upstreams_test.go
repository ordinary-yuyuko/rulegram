package llmupstreams

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/secrets"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type fakeNodeUsage []NodeRef

func (f fakeNodeUsage) GroupLLMUpstreamUsers(context.Context, int64, int64) ([]NodeRef, error) {
	return f, nil
}

func (e *tplEnv) template(t *testing.T, name, baseURL string) int64 {
	t.Helper()
	tpl, err := e.svc.CreateTemplate(context.Background(), 1, TemplateInput{Name: name, Protocol: store.ProtocolOpenAI, BaseURL: baseURL})
	if err != nil {
		t.Fatal(err)
	}
	return tpl.ID
}

func opReason(err error) string {
	var op *OpError
	if errors.As(err, &op) {
		return op.Reason
	}
	return ""
}

func isTemplateUnavailable(err error) bool {
	var op *OpError
	return errors.As(err, &op) && op.Reason == ReasonInvalidInput && len(op.Fields) == 1 &&
		op.Fields[0] == (FieldError{Field: "template_id", Code: CodeTemplateUnavailable})
}

const gcKey = "sk-group-key-abcdef123456"

func TestGroupLLMUpstreamLimit(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	gid := e.group(t, -100)
	tid := e.template(t, "t", "https://a.example.com")
	if _, err := e.svc.SetSettings(ctx, 1, limitUpdate(3)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 12)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "c" + string(rune('a'+i)), Key: gcKey})
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case opReason(err) != ReasonLimitReached:
			t.Fatalf("unexpected: %v", err)
		}
	}
	n, err := store.CountGroupLLMUpstreams(ctx, e.db, gid)
	if err != nil || n != 3 || ok != 3 {
		t.Fatalf("rows %d ok %d %v", n, ok, err)
	}

	if _, err := e.svc.SetSettings(ctx, 1, limitUpdate(2)); err != nil {
		t.Fatal(err)
	}
	v, err := e.svc.ListForGroup(ctx, gid)
	if err != nil || v.GroupLLMUpstreamCount != 3 || v.GroupLLMUpstreamLimit != 2 {
		t.Fatalf("after lowering: %+v %v", v, err)
	}
	if _, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "more", Key: gcKey}); opReason(err) != ReasonLimitReached {
		t.Fatalf("create over lowered limit: %v", err)
	}
}

func TestCreateGroupLLMUpstreamTemplateUnavailable(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	gid := e.group(t, -100)
	tid := e.template(t, "t", "https://a.example.com")
	off := false
	if _, err := e.svc.UpdateTemplate(ctx, 1, tid, TemplateUpdate{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{tid, 999999} {
		if _, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: id, Name: "c", Key: gcKey}); !isTemplateUnavailable(err) {
			t.Fatalf("template %d: %v", id, err)
		}
	}
}

func TestDeleteTemplateRace(t *testing.T) {
	ctx := context.Background()
	t.Run("create first", func(t *testing.T) {
		e := tplSetup(t)
		gid := e.group(t, -100)
		tid := e.template(t, "t", "https://a.example.com")
		tx := e.db.Begin()
		gc := store.GroupLLMUpstream{GroupID: gid, TemplateID: &tid, Name: "c"}
		if err := store.CreateGroupLLMUpstream(ctx, tx, &gc); err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		done := make(chan error)
		go func() { done <- e.svc.DeleteTemplate(ctx, 1, tid) }()
		if err := tx.Commit().Error; err != nil {
			t.Fatal(err)
		}
		if err := <-done; opReason(err) != ReasonTemplateInUse {
			t.Fatalf("delete: %v", err)
		}
	})
	t.Run("delete first", func(t *testing.T) {
		e := tplSetup(t)
		gid := e.group(t, -100)
		tid := e.template(t, "t", "https://a.example.com")
		tx := e.db.Begin()
		if _, err := store.LockTemplate(ctx, tx, tid); err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		done := make(chan error)
		go func() {
			_, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "c", Key: gcKey})
			done <- err
		}()
		if err := store.DeleteTemplate(ctx, tx, tid); err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		if err := tx.Commit().Error; err != nil {
			t.Fatal(err)
		}
		if err := <-done; !isTemplateUnavailable(err) {
			t.Fatalf("create: %v", err)
		}
	})
}

func TestGroupLLMUpstreamNamesAndKey(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	g1, g2 := e.group(t, -100), e.group(t, -200)
	tid := e.template(t, "t", "https://API.example.com:443/v1")
	v, err := e.svc.CreateGroupLLMUpstream(ctx, 1, g1, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "same", Key: gcKey})
	if err != nil {
		t.Fatal(err)
	}
	if v.Host != "https://api.example.com" || v.Protocol != store.ProtocolOpenAI || v.Template.ID != tid || !v.Usable || v.KeyLast4 == nil || *v.KeyLast4 != "3456" {
		t.Fatalf("view: %+v", v)
	}
	if _, err := e.svc.CreateGroupLLMUpstream(ctx, 1, g1, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "same", Key: gcKey}); opReason(err) != ReasonNameTaken {
		t.Fatalf("dup in group: %v", err)
	}
	v2, err := e.svc.CreateGroupLLMUpstream(ctx, 1, g2, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "same", Key: gcKey})
	if err != nil {
		t.Fatalf("same name other group: %v", err)
	}

	gc, err := store.GetGroupLLMUpstream(ctx, e.db, g1, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(gc.KeyCiphertext, []byte{0x00}) || len(gc.KeyCiphertext) < 2 {
		t.Fatalf("placeholder left: %x", gc.KeyCiphertext)
	}
	if pt, err := e.key.Open(secrets.GroupLLMUpstreamOwner(v.ID), gc.KeyCiphertext); err != nil || string(pt) != gcKey {
		t.Fatalf("open own: %q %v", pt, err)
	}
	if _, err := e.key.Open(secrets.GroupLLMUpstreamOwner(v2.ID), gc.KeyCiphertext); err == nil {
		t.Fatal("opened with another owner")
	}

	empty, newKey, renamed := "", "sk-new-group-key-zzzz9999", "renamed"
	if _, err := e.svc.UpdateGroupLLMUpstream(ctx, 2, g1, v.ID, UpdateGroupLLMUpstreamInput{Key: &empty}); opReason(err) != ReasonInvalidInput {
		t.Fatalf("empty key: %v", err)
	}
	off := false
	if _, err := e.svc.UpdateTemplate(ctx, 1, tid, TemplateUpdate{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	u, err := e.svc.UpdateGroupLLMUpstream(ctx, 2, g1, v.ID, UpdateGroupLLMUpstreamInput{Name: &renamed, Key: &newKey})
	if err != nil || u.Name != renamed || *u.KeyLast4 != "9999" || u.Usable || u.UnusableReason == nil || *u.UnusableReason != ReasonTemplateDisabled {
		t.Fatalf("update with template disabled: %+v %v", u, err)
	}
	gc, _ = store.GetGroupLLMUpstream(ctx, e.db, g1, v.ID)
	if pt, err := e.key.Open(secrets.GroupLLMUpstreamOwner(v.ID), gc.KeyCiphertext); err != nil || string(pt) != newKey {
		t.Fatalf("new key: %q %v", pt, err)
	}
	if _, err := e.svc.UpdateGroupLLMUpstream(ctx, 2, g2, v.ID, UpdateGroupLLMUpstreamInput{Name: &renamed}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other group: %v", err)
	}
}

func TestDeleteGroupLLMUpstream(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	gid := e.group(t, -100)
	tid := e.template(t, "t", "https://a.example.com")
	v, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "c", Key: gcKey})
	if err != nil {
		t.Fatal(err)
	}
	e.svc.o.NodeUsage = fakeNodeUsage{{BlueprintID: 4, NodeID: "n9", BlueprintName: "BP", NodeName: "Judge"}}
	err = e.svc.DeleteGroupLLMUpstream(ctx, gid, v.ID)
	var op *OpError
	if !errors.As(err, &op) || op.Reason != ReasonInUse || len(op.Fields) != 1 ||
		op.Fields[0] != (FieldError{Field: "blueprints/4/nodes/n9", Code: "BP / Judge"}) {
		t.Fatalf("in use: %v", err)
	}
	if _, err := store.GetGroupLLMUpstream(ctx, e.db, gid, v.ID); err != nil {
		t.Fatalf("deleted anyway: %v", err)
	}
	e.svc.o.NodeUsage = NoNodeUsage
	if err := e.svc.DeleteGroupLLMUpstream(ctx, e.group(t, -200), v.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other group: %v", err)
	}
	if err := e.svc.DeleteGroupLLMUpstream(ctx, gid, v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetGroupLLMUpstream(ctx, e.db, gid, v.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("still there: %v", err)
	}
}

func TestListForGroup(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	gid := e.group(t, -100)
	e.llmUpstream(t, "")
	on := e.template(t, "on", "https://a.example.com/v1")
	off := e.template(t, "off", "https://b.example.com")
	v, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: off, Name: "c", Key: gcKey})
	if err != nil {
		t.Fatal(err)
	}
	disabled := false
	if _, err := e.svc.UpdateTemplate(ctx, 1, off, TemplateUpdate{Enabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	l, err := e.svc.ListForGroup(ctx, gid)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.PlatformLLMUpstreams) != 1 || l.PlatformLLMUpstreams[0].Usable || *l.PlatformLLMUpstreams[0].UnusableReason != ReasonLLMUpstreamDisabled || len(l.PlatformLLMUpstreams[0].Presets) != 0 {
		t.Fatalf("platform: %+v", l.PlatformLLMUpstreams)
	}
	if len(l.Templates) != 1 || l.Templates[0] != (GroupTemplateView{ID: on, Name: "on", Protocol: store.ProtocolOpenAI, Host: "https://a.example.com"}) {
		t.Fatalf("templates: %+v", l.Templates)
	}
	if len(l.GroupLLMUpstreams) != 1 || l.GroupLLMUpstreams[0].ID != v.ID || l.GroupLLMUpstreams[0].Usable || l.GroupLLMUpstreamCount != 1 ||
		l.GroupLLMUpstreamLimit != store.DefaultGroupLLMUpstreamLimit || l.Delegation {
		t.Fatalf("group: %+v", l)
	}
	if _, err := e.svc.ListForGroup(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing group: %v", err)
	}
}

func TestListForGroupQuotaZero(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	gid := e.group(t, -100)
	other := e.group(t, -200)
	var ids []int64
	for i := 0; i < 3; i++ {
		id := e.llmUpstream(t, gcKey)
		now := time.Now()
		if err := store.CreateLLMUpstreamPreset(ctx, e.db, &store.LLMUpstreamPreset{LLMUpstreamID: id, DisplayName: "m", ModelID: "m", ExtraParams: "{}", CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := e.db.Model(&store.LLMUpstream{}).Where("id = ?", id).Updates(map[string]any{"enabled": true, "quota_unit": "calls", "quota_period": "week", "quota_limit": 0}).Error; err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	e.setException(t, ids[0], gid, nil, nil, ptr[int64](0))
	e.setException(t, ids[1], gid, ptr("calls"), ptr("week"), ptr[int64](5))
	e.setException(t, ids[2], other, nil, nil, ptr[int64](0))
	l, err := e.svc.ListForGroup(ctx, gid)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]GroupPlatformLLMUpstreamView{}
	for _, p := range l.PlatformLLMUpstreams {
		byID[p.ID] = p
	}
	if p := byID[ids[0]]; p.Usable || p.UnusableReason == nil || *p.UnusableReason != ReasonQuotaZero {
		t.Fatalf("exception zero: %+v", p)
	}
	for _, id := range ids[1:] {
		if p := byID[id]; !p.Usable || p.UnusableReason != nil {
			t.Fatalf("%d: %+v", id, p)
		}
	}
}

func TestGroupLLMUpstreamCustomLimit(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	tid := e.template(t, "t", "https://a.example.com")
	if _, err := e.svc.SetSettings(ctx, 1, limitUpdate(2)); err != nil {
		t.Fatal(err)
	}
	setCustom := func(gid int64, n *int) {
		t.Helper()
		if err := e.db.Model(&store.Group{}).Where("id = ?", gid).UpdateColumn("llm_upstream_limit", n).Error; err != nil {
			t.Fatal(err)
		}
	}
	fill := func(gid int64, prefix string, want int) {
		t.Helper()
		for i := 0; i < want; i++ {
			if _, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: prefix + string(rune('a'+i)), Key: gcKey}); err != nil {
				t.Fatalf("create %d: %v", i, err)
			}
		}
		if _, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: prefix + "over", Key: gcKey}); opReason(err) != ReasonLimitReached {
			t.Fatalf("create over limit %d: %v", want, err)
		}
		v, err := e.svc.ListForGroup(ctx, gid)
		if err != nil || v.GroupLLMUpstreamCount != want || v.GroupLLMUpstreamLimit != want {
			t.Fatalf("list: %+v %v", v, err)
		}
	}
	effective := func(gid int64, wantLimit int, wantCustom bool) {
		t.Helper()
		var g store.Group
		if err := e.db.First(&g, gid).Error; err != nil {
			t.Fatal(err)
		}
		l, c, err := e.svc.EffectiveGroupLimit(ctx, &g)
		if err != nil || l != wantLimit || c != wantCustom {
			t.Fatalf("effective: %d %v %v", l, c, err)
		}
	}

	higher, lower, dflt := e.group(t, -101), e.group(t, -102), e.group(t, -103)
	four, one := 4, 1
	setCustom(higher, &four)
	setCustom(lower, &one)
	effective(higher, 4, true)
	effective(lower, 1, true)
	effective(dflt, 2, false)
	fill(higher, "h", 4)
	fill(lower, "l", 1)
	fill(dflt, "d", 2)

	setCustom(higher, nil)
	effective(higher, 2, false)
	v, err := e.svc.ListForGroup(ctx, higher)
	if err != nil || v.GroupLLMUpstreamCount != 4 || v.GroupLLMUpstreamLimit != 2 {
		t.Fatalf("after clearing: %+v %v", v, err)
	}
}

func TestGroupLLMUpstreamRetry(t *testing.T) {
	ctx := context.Background()
	e := tplSetup(t)
	e.svc.o.Defaults = Effective{Timeout: 30 * time.Second, MaxRetries: 2, Backoff: time.Second}
	e.svc.o.TaskTimeout = 120 * time.Second
	def := e.svc.o.Defaults
	gid := e.group(t, -100)
	tid := e.template(t, "t", "https://a.example.com")

	_, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "bad", Key: gcKey, Retry: &RetrySettings{MaxRetries: ptr(6)}})
	var op *OpError
	if !errors.As(err, &op) || !reflect.DeepEqual(op.Fields, []FieldError{{"retry.max_retries", CodeOutOfRange}}) {
		t.Fatalf("create bad: %v", err)
	}

	v, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "c", Key: gcKey, Retry: &RetrySettings{MaxRetries: ptr(1)}})
	if err != nil {
		t.Fatal(err)
	}
	if *v.Retry.MaxRetries != 1 || v.Effective != (Effective{Timeout: 30 * time.Second, MaxRetries: 1, Backoff: time.Second}) || len(v.Warnings) != 0 {
		t.Fatalf("view: %+v", v)
	}
	v, err = e.svc.UpdateGroupLLMUpstream(ctx, 1, gid, v.ID, UpdateGroupLLMUpstreamInput{Name: ptr("c2")})
	if err != nil || v.Retry.MaxRetries == nil || *v.Retry.MaxRetries != 1 {
		t.Fatalf("retry not kept: %+v %v", v, err)
	}
	v, err = e.svc.UpdateGroupLLMUpstream(ctx, 1, gid, v.ID, UpdateGroupLLMUpstreamInput{Retry: &RetrySettings{TimeoutMS: ptr(int64(60000))}})
	if err != nil || v.Retry.MaxRetries != nil || !reflect.DeepEqual(v.Warnings, []string{WarningRetriesExceedTaskTimeout}) {
		t.Fatalf("replace: %+v %v", v, err)
	}
	l, err := e.svc.ListForGroup(ctx, gid)
	if err != nil || len(l.GroupLLMUpstreams) != 1 || !reflect.DeepEqual(l.GroupLLMUpstreams[0].Warnings, []string{WarningRetriesExceedTaskTimeout}) ||
		l.GroupLLMUpstreams[0].Effective.Timeout != 60*time.Second {
		t.Fatalf("list: %+v %v", l.GroupLLMUpstreams, err)
	}
	_, err = e.svc.UpdateGroupLLMUpstream(ctx, 1, gid, v.ID, UpdateGroupLLMUpstreamInput{Retry: &RetrySettings{TimeoutMS: ptr(int64(120001))}})
	if !errors.As(err, &op) || !reflect.DeepEqual(op.Fields, []FieldError{{"retry.timeout_ms", CodeOutOfRange}}) {
		t.Fatalf("update bad: %v", err)
	}
	v, err = e.svc.UpdateGroupLLMUpstream(ctx, 1, gid, v.ID, UpdateGroupLLMUpstreamInput{Retry: &RetrySettings{}})
	if err != nil || v.Retry != (RetrySettings{}) || v.Effective != def || len(v.Warnings) != 0 {
		t.Fatalf("cleared: %+v %v", v, err)
	}
}
