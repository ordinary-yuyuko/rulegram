package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

func tx(t *testing.T, db *gorm.DB, fn func(tx *gorm.DB) error) error {
	t.Helper()
	return db.Transaction(fn)
}

func TestPlatformLLMUpstreamsAndPresets(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)

	var a, b store.LLMUpstream
	err := tx(t, db, func(tx *gorm.DB) error {
		b = store.LLMUpstream{Name: "b", Protocol: store.ProtocolOpenAI, BaseURL: "https://b", Enabled: true, CreatedBy: 1, UpdatedBy: 1}
		if err := store.CreateLLMUpstream(ctx, tx, &b); err != nil {
			return err
		}
		a = store.LLMUpstream{Name: "a", Protocol: store.ProtocolJev, BaseURL: "https://a", Enabled: true, CreatedBy: 1, UpdatedBy: 1}
		return store.CreateLLMUpstream(ctx, tx, &a)
	})
	if err != nil {
		t.Fatal(err)
	}
	err = tx(t, db, func(tx *gorm.DB) error {
		return store.CreateLLMUpstream(ctx, tx, &store.LLMUpstream{Name: "a", Protocol: store.ProtocolJev, BaseURL: "https://x", CreatedBy: 1, UpdatedBy: 1})
	})
	if !errors.Is(err, store.ErrDuplicate) {
		t.Fatalf("dup LLM upstream: %v", err)
	}

	var m1, m2 store.LLMUpstreamPreset
	err = tx(t, db, func(tx *gorm.DB) error {
		m1 = store.LLMUpstreamPreset{LLMUpstreamID: b.ID, DisplayName: "m1", ModelID: "x", ExtraParams: "{}", CreatedBy: 1}
		m2 = store.LLMUpstreamPreset{LLMUpstreamID: b.ID, DisplayName: "m2", ModelID: "x", ExtraParams: "{}", CreatedBy: 1}
		if err := store.CreateLLMUpstreamPreset(ctx, tx, &m1); err != nil {
			return err
		}
		return store.CreateLLMUpstreamPreset(ctx, tx, &m2)
	})
	if err != nil {
		t.Fatal(err)
	}
	err = tx(t, db, func(tx *gorm.DB) error {
		return store.CreateLLMUpstreamPreset(ctx, tx, &store.LLMUpstreamPreset{LLMUpstreamID: b.ID, DisplayName: "m1", ModelID: "y", ExtraParams: "{}", CreatedBy: 1})
	})
	if !errors.Is(err, store.ErrDuplicate) {
		t.Fatalf("dup model: %v", err)
	}

	rows, err := store.ListLLMUpstreams(ctx, db)
	if err != nil || len(rows) != 2 || rows[0].ID != b.ID || rows[1].ID != a.ID || rows[0].PresetCount != 2 || rows[1].PresetCount != 0 {
		t.Fatalf("list LLM upstreams: %+v %v", rows, err)
	}
	ms, err := store.ListLLMUpstreamPresets(ctx, db, b.ID)
	if err != nil || len(ms) != 2 || ms[0].ID != m1.ID || ms[1].ID != m2.ID {
		t.Fatalf("list models: %+v %v", ms, err)
	}
	if got, err := store.GetLLMUpstreamPreset(ctx, db, b.ID, m1.ID); err != nil || got.DisplayName != "m1" {
		t.Fatalf("get model: %+v %v", got, err)
	}
	if _, err := store.GetLLMUpstreamPreset(ctx, db, a.ID, m1.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get model wrong LLM upstream: %v", err)
	}
	if _, err := store.GetLLMUpstream(ctx, db, a.ID+b.ID+100); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get missing LLM upstream: %v", err)
	}

	err = tx(t, db, func(tx *gorm.DB) error {
		c, err := store.LockLLMUpstream(ctx, tx, a.ID)
		if err != nil {
			return err
		}
		c.Name, c.BaseURL, c.Enabled = "a2", "https://ignored", false
		if err := store.UpdateLLMUpstream(ctx, tx, c, "Name", "Enabled"); err != nil {
			return err
		}
		return store.BumpLLMUpstreamRev(ctx, tx, a.ID)
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.GetLLMUpstream(ctx, db, a.ID)
	if err != nil || got.Name != "a2" || got.BaseURL != "https://a" || got.Enabled || got.Rev != 1 {
		t.Fatalf("after update: %+v %v", got, err)
	}

	err = tx(t, db, func(tx *gorm.DB) error {
		m1.ModelID = "z"
		if err := store.UpdateLLMUpstreamPreset(ctx, tx, &m1, "ModelID"); err != nil {
			return err
		}
		if err := store.DeleteLLMUpstreamPreset(ctx, tx, a.ID, m2.ID); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("delete model wrong LLM upstream: %v", err)
		}
		return store.DeleteLLMUpstreamPreset(ctx, tx, b.ID, m2.ID)
	})
	if err != nil {
		t.Fatal(err)
	}
	ms, _ = store.ListLLMUpstreamPresets(ctx, db, b.ID)
	if len(ms) != 1 || ms[0].ModelID != "z" {
		t.Fatalf("models after: %+v", ms)
	}
}

func TestTemplatesAndGroupLLMUpstreams(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g1 := newGroup(t, db, -2001)
	g2 := newGroup(t, db, -2002)

	var t1, t2 store.LLMUpstreamTemplate
	err := tx(t, db, func(tx *gorm.DB) error {
		t1 = store.LLMUpstreamTemplate{Name: "t1", Protocol: store.ProtocolOpenAI, BaseURL: "https://t1", Enabled: true, CreatedBy: 1, UpdatedBy: 1}
		t2 = store.LLMUpstreamTemplate{Name: "t2", Protocol: store.ProtocolAnthropic, BaseURL: "https://t2", Enabled: true, CreatedBy: 1, UpdatedBy: 1}
		if err := store.CreateTemplate(ctx, tx, &t1); err != nil {
			return err
		}
		return store.CreateTemplate(ctx, tx, &t2)
	})
	if err != nil {
		t.Fatal(err)
	}
	err = tx(t, db, func(tx *gorm.DB) error {
		return store.CreateTemplate(ctx, tx, &store.LLMUpstreamTemplate{Name: "t1", Protocol: store.ProtocolJev, BaseURL: "https://x", CreatedBy: 1, UpdatedBy: 1})
	})
	if !errors.Is(err, store.ErrDuplicate) {
		t.Fatalf("dup template: %v", err)
	}

	mk := func(groupID, templateID int64, name string) (*store.GroupLLMUpstream, error) {
		c := &store.GroupLLMUpstream{GroupID: groupID, TemplateID: &templateID, Name: name, CreatedBy: 1, UpdatedBy: 1}
		return c, tx(t, db, func(tx *gorm.DB) error {
			if _, err := store.LockGroupByID(ctx, tx, groupID); err != nil {
				return err
			}
			return store.CreateGroupLLMUpstream(ctx, tx, c)
		})
	}
	c1, err := mk(g1.ID, t1.ID, "x")
	if err != nil {
		t.Fatal(err)
	}
	c2, err := mk(g1.ID, t1.ID, "y")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mk(g2.ID, t1.ID, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := mk(g1.ID, t2.ID, "x"); !errors.Is(err, store.ErrDuplicate) {
		t.Fatalf("dup group LLM upstream: %v", err)
	}
	if _, err := mk(g1.ID+g2.ID+100, t1.ID, "z"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("lock missing group: %v", err)
	}

	rows, err := store.ListTemplates(ctx, db)
	if err != nil || len(rows) != 2 || rows[0].ID != t1.ID || rows[0].GroupCount != 2 || rows[1].GroupCount != 0 {
		t.Fatalf("list templates: %+v %v", rows, err)
	}
	if n, g, err := store.CountGroupLLMUpstreamsOfTemplate(ctx, db, t1.ID); err != nil || n != 3 || g != 2 {
		t.Fatalf("count of t1: %d %d %v", n, g, err)
	}
	if n, g, err := store.CountGroupLLMUpstreamsOfTemplate(ctx, db, t2.ID); err != nil || n != 0 || g != 0 {
		t.Fatalf("count of t2: %d %d %v", n, g, err)
	}

	l4 := "abcd"
	err = tx(t, db, func(tx *gorm.DB) error {
		return store.SetGroupLLMUpstreamKey(ctx, tx, c1.ID, []byte{1, 2, 3}, &l4)
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.GetGroupLLMUpstream(ctx, db, g1.ID, c1.ID)
	if err != nil || string(got.KeyCiphertext) != "\x01\x02\x03" || got.KeyLast4 == nil || *got.KeyLast4 != "abcd" || got.Template.Name != "t1" {
		t.Fatalf("get group LLM upstream: %+v %v", got, err)
	}
	if _, err := store.GetGroupLLMUpstream(ctx, db, g2.ID, c1.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get group LLM upstream wrong group: %v", err)
	}
	list, err := store.ListGroupLLMUpstreams(ctx, db, g1.ID)
	if err != nil || len(list) != 2 || list[0].ID != c1.ID || list[1].ID != c2.ID || list[1].Template.BaseURL != "https://t1" || !list[1].Template.Enabled || string(list[1].KeyCiphertext) != "\x00" {
		t.Fatalf("list group LLM upstreams: %+v %v", list, err)
	}
	if n, err := store.CountGroupLLMUpstreams(ctx, db, g1.ID); err != nil || n != 2 {
		t.Fatalf("count group LLM upstreams: %d %v", n, err)
	}

	err = tx(t, db, func(tx *gorm.DB) error {
		c2.Name, c2.UpdatedBy = "y2", 7
		if err := store.UpdateGroupLLMUpstream(ctx, tx, c2, "Name", "UpdatedBy"); err != nil {
			return err
		}
		if err := store.DeleteGroupLLMUpstream(ctx, tx, g2.ID, c1.ID); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("delete wrong group: %v", err)
		}
		return store.DeleteGroupLLMUpstream(ctx, tx, g1.ID, c1.ID)
	})
	if err != nil {
		t.Fatal(err)
	}
	list, _ = store.ListGroupLLMUpstreams(ctx, db, g1.ID)
	if len(list) != 1 || list[0].Name != "y2" || list[0].UpdatedBy != 7 {
		t.Fatalf("after update: %+v", list)
	}

	err = tx(t, db, func(tx *gorm.DB) error {
		tp, err := store.LockTemplate(ctx, tx, t2.ID)
		if err != nil {
			return err
		}
		tp.Enabled = false
		if err := store.UpdateTemplate(ctx, tx, tp, "Enabled"); err != nil {
			return err
		}
		return store.DeleteTemplate(ctx, tx, t2.ID)
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetTemplate(ctx, db, t2.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("template after delete: %v", err)
	}
}

func TestGroupLLMUpstreamLimit(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	n, by, at, err := store.GetGroupLLMUpstreamLimit(ctx, db)
	if err != nil || n != store.DefaultGroupLLMUpstreamLimit || by != nil || at != nil {
		t.Fatalf("default: %d %v %v %v", n, by, at, err)
	}
	when := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if err := tx(t, db, func(tx *gorm.DB) error { return store.SetGroupLLMUpstreamLimit(ctx, tx, 3, 42, when) }); err != nil {
		t.Fatal(err)
	}
	n, by, at, err = store.GetGroupLLMUpstreamLimit(ctx, db)
	if err != nil || n != 3 || by == nil || *by != 42 || at == nil || !at.Equal(when) {
		t.Fatalf("set: %d %v %v %v", n, by, at, err)
	}
}

func TestProgramIdentitySetting(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	if v, by, at, err := store.GetProgramIdentity(ctx, db); err != nil || v != nil || by != nil || at != nil {
		t.Fatalf("default: %v %v %v %v", v, by, at, err)
	}
	when := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	want := store.ProgramIdentity{Enabled: false, Referer: "https://example.com/bot", Title: "MyBot"}
	if err := tx(t, db, func(tx *gorm.DB) error { return store.SetProgramIdentity(ctx, tx, want, 42, when) }); err != nil {
		t.Fatal(err)
	}
	v, by, at, err := store.GetProgramIdentity(ctx, db)
	if err != nil || v == nil || *v != want || by == nil || *by != 42 || at == nil || !at.Equal(when) {
		t.Fatalf("set: %v %v %v %v", v, by, at, err)
	}
}

func TestGetUserDisplayNames(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	if _, err := store.UpsertUserByTelegramID(ctx, db, store.Profile{TelegramID: 11, DisplayName: "Alice"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetUserDisplayNames(ctx, db, []int64{11, 12})
	if err != nil || len(got) != 1 || got[11] != "Alice" {
		t.Fatalf("names: %v %v", got, err)
	}
	if got, err := store.GetUserDisplayNames(ctx, db, nil); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v %v", got, err)
	}
}

func TestInsertUsageRecordNulls(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	at := time.Date(2026, 12, 19, 1, 2, 3, 0, time.UTC)
	in, st := int64(5), 200
	full := store.UsageRecord{At: at, GroupID: 1, LLMUpstreamKind: "platform", LLMUpstreamID: 2, RequestedModel: "m", ResponseModel: new("r"), KeyType: "platform", InputTokens: &in, DurationMS: 9, Outcome: "ok", UpstreamStatus: &st, TaskRef: new("t")}
	bare := store.UsageRecord{At: at, GroupID: 1, LLMUpstreamKind: "group", LLMUpstreamID: 3, RequestedModel: "m", KeyType: "group", DurationMS: 1, Outcome: "timeout_network"}
	for _, r := range []*store.UsageRecord{&full, &bare} {
		if err := tx(t, db, func(tx *gorm.DB) error { return store.InsertUsageRecord(ctx, tx, r) }); err != nil {
			t.Fatal(err)
		}
	}
	var got []store.UsageRecord
	if err := db.Order("id").Find(&got).Error; err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("rows: %d", len(got))
	}
	f, b := got[0], got[1]
	if f.ResponseModel == nil || *f.ResponseModel != "r" || f.InputTokens == nil || *f.InputTokens != 5 || f.OutputTokens != nil || f.UpstreamStatus == nil || *f.UpstreamStatus != 200 || f.TaskRef == nil || *f.TaskRef != "t" || !f.At.Equal(at) {
		t.Fatalf("full: %+v", f)
	}
	if b.ResponseModel != nil || b.InputTokens != nil || b.OutputTokens != nil || b.UpstreamStatus != nil || b.TaskRef != nil {
		t.Fatalf("bare: %+v", b)
	}
}
