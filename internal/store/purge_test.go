package store_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

func m8bIntp(n int) *int              { return &n }
func m8bBoolp(b bool) *bool           { return &b }
func m8bTimep(t time.Time) *time.Time { return &t }
func m8bInt64p(n int64) *int64        { return &n }
func m8bStrp(v string) *string        { return &v }

type m8bFixture struct {
	gid, chatID int64
	bpIDs       []int64
}

func m8bFullGroup(t *testing.T, db *gorm.DB, chatID int64, upstreamID, tplID int64) m8bFixture {
	t.Helper()
	ctx := context.Background()
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	g := store.Group{ChatID: chatID, Title: "g", Type: "supergroup", BotStatus: store.BotStatusLeft, JoinedAt: now, LeftAt: m8bTimep(now),
		AdminsSyncedAt: m8bTimep(now), LLMUpstreamDelegation: true, BlueprintLimit: m8bIntp(3), LLMUpstreamLimit: m8bIntp(2),
		DeleteServiceMessages: `["join"]`, MuteChannelAsBan: true, GrantReferences: m8bBoolp(true), GrantPublicPages: m8bBoolp(false),
		GrantImages: m8bBoolp(true), GrantPersonalChannel: m8bBoolp(true), GrantImageStorage: m8bBoolp(false),
		RetentionCapRecords: m8bIntp(500), RetentionCapDays: m8bIntp(-1), RetentionRecords: m8bIntp(200), RetentionDays: m8bIntp(30),
		RecordExportDelegation: true, ServiceBotKind: store.ServiceBotKindUser, ServiceBotID: m8bInt64p(-chatID), ServiceBotEpoch: 3,
		ServiceBotDownSince: m8bTimep(now), InstanceBotGrant: m8bBoolp(true), ServiceBotDelegation: true, SendNodesDelegation: true}
	if err := db.Create(&store.UserBot{BotID: -chatID, OwnerTgID: 1, Username: "b", Name: "b", TokenRev: -chatID, TokenState: store.UserBotTokenOK, RegisteredAt: now}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Omit("Group").Create(&store.UserBotGrant{BotID: -chatID, GroupID: g.ID, Allowed: true, ChangedAt: now}).Error; err != nil {
		t.Fatal(err)
	}
	fx := m8bFixture{gid: g.ID, chatID: chatID}
	err := db.Transaction(func(tx *gorm.DB) error {
		f := store.BlueprintFolder{GroupID: g.ID, Name: "f", CreatedBy: 1, CreatedAt: now, UpdatedAt: now}
		if err := store.InsertFolder(ctx, tx, &f); err != nil {
			return err
		}
		for i, name := range []string{"a", "b"} {
			b := store.Blueprint{GroupID: g.ID, FolderID: f.ID, Position: i, Name: name, Event: store.EventMessage, CurrentVersion: 2, SourceConfig: "{}"}
			if err := store.InsertBlueprint(ctx, tx, &b); err != nil {
				return err
			}
			fx.bpIDs = append(fx.bpIDs, b.ID)
			var last store.BlueprintVersion
			for v := 1; v <= 2; v++ {
				last = store.BlueprintVersion{BlueprintID: b.ID, GroupID: g.ID, Version: v, Graph: "{}", SavedBy: 1, SavedAt: now}
				if err := store.InsertVersion(ctx, tx, &last); err != nil {
					return err
				}
			}
			r := store.ExecutionRecord{CreatedAt: now, GroupID: g.ID, BlueprintID: b.ID, BlueprintName: name, VersionID: last.ID,
				Event: store.EventMessage, Trigger: "auto", TaskID: "t", Summary: "{}", Trace: "{}"}
			if err := store.InsertRecord(ctx, tx, &r); err != nil {
				return err
			}
			if err := store.InsertRecordLabels(ctx, tx, r.ID, g.ID, []string{"x"}); err != nil {
				return err
			}
			exp := now.Add(time.Hour)
			if err := store.InsertImageRefs(ctx, tx, []store.ImageRef{{GroupID: g.ID, Key: strings.Repeat("a", 64), Strong: true, RecordID: &r.ID},
				{GroupID: g.ID, Key: strings.Repeat("a", 64), Strong: true, ExpiresAt: &exp}}); err != nil {
				return err
			}
		}
		if err := store.InsertActionLog(ctx, tx, &store.ActionLog{CreatedAt: now, GroupID: g.ID, Source: store.ActionSourceGroupSetting, Action: "delete_service_message", Result: store.ActionResultOK}); err != nil {
			return err
		}
		if err := tx.Omit("Group", "Template").Create(&store.GroupLLMUpstream{GroupID: g.ID, TemplateID: &tplID, Name: "own", KeyCiphertext: []byte("k"), CreatedBy: 1, UpdatedBy: 1, CreatedAt: now, UpdatedAt: now}).Error; err != nil {
			return err
		}
		if err := tx.Omit("Group").Create(&store.GroupAdmin{GroupID: g.ID, TelegramID: 1, AdminType: store.AdminTypeOwner, DisplayName: "o"}).Error; err != nil {
			return err
		}
		if err := tx.Omit("Group", "LLMUpstream").Create(&store.LLMUpstreamGroupQuota{LLMUpstreamID: upstreamID, GroupID: g.ID, QuotaLimit: func() *int64 { n := int64(5); return &n }(), UpdatedBy: 1, UpdatedAt: now}).Error; err != nil {
			return err
		}
		if err := store.InsertRecordExport(ctx, tx, &store.RecordExport{GroupID: g.ID, SubmittedAt: now, Filter: "{}", LimitMode: "all",
			Status: store.RecordExportQueued, CountsTowardLimit: true, MatchedCount: 1}); err != nil {
			return err
		}
		if err := tx.Create(&store.GroupAllowlistEntry{ChatID: chatID, Source: "manual", CreatedBy: 1, CreatedAt: now}).Error; err != nil {
			return err
		}
		if err := tx.Create(&store.AdmissionRequest{ChatID: chatID, Title: "g", FirstSeenAt: now, LastSeenAt: now, Count: 1, Status: store.AdmissionRejected}).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	addUsage(t, db, store.UsageRecord{At: now, GroupID: g.ID, LLMUpstreamID: upstreamID})
	return fx
}

func m8bCount(t *testing.T, db *gorm.DB, model any, where string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := db.Model(model).Where(where, args...).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

type m8bSnap struct {
	counts map[string]int64
	group  store.Group
}

func m8bSnapshot(t *testing.T, db *gorm.DB, fx m8bFixture) m8bSnap {
	t.Helper()
	s := m8bSnap{counts: map[string]int64{}}
	gid := fx.gid
	for name, c := range map[string]struct {
		m any
		w string
		a any
	}{
		"folders":    {&store.BlueprintFolder{}, "group_id = ?", gid},
		"blueprints": {&store.Blueprint{}, "group_id = ?", gid},
		"versions":   {&store.BlueprintVersion{}, "group_id = ?", gid},
		"records":    {&store.ExecutionRecord{}, "group_id = ?", gid},
		"labels":     {&store.ExecutionRecordLabel{}, "group_id = ?", gid},
		"refs":       {&store.ImageRef{}, "group_id = ?", gid},
		"logs":       {&store.ActionLog{}, "group_id = ?", gid},
		"upstreams":  {&store.GroupLLMUpstream{}, "group_id = ?", gid},
		"admins":     {&store.GroupAdmin{}, "group_id = ?", gid},
		"usage":      {&store.UsageRecord{}, "group_id = ?", gid},
		"quotas":     {&store.LLMUpstreamGroupQuota{}, "group_id = ?", gid},
		"allowlist":  {&store.GroupAllowlistEntry{}, "chat_id = ?", fx.chatID},
		"requests":   {&store.AdmissionRequest{}, "chat_id = ?", fx.chatID},
		"exports":    {&store.RecordExport{}, "group_id = ? AND purge = ?", []any{gid, false}},
		"grants":     {&store.UserBotGrant{}, "group_id = ?", gid},
	} {
		if args, ok := c.a.([]any); ok {
			s.counts[name] = m8bCount(t, db, c.m, c.w, args...)
			continue
		}
		s.counts[name] = m8bCount(t, db, c.m, c.w, c.a)
	}
	if err := db.Take(&s.group, gid).Error; err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPurgeGroupContent(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	if err := store.PutPoolImage(ctx, db, store.PoolImage{Key: strings.Repeat("a", 64), Bytes: 1, Width: 1, Height: 1}, now); err != nil {
		t.Fatal(err)
	}
	up := store.LLMUpstream{Name: "p", Protocol: store.ProtocolJev, BaseURL: "https://x", Enabled: true}
	if err := db.Create(&up).Error; err != nil {
		t.Fatal(err)
	}
	tpl := store.LLMUpstreamTemplate{Name: "m8b-tpl", Protocol: store.ProtocolJev, BaseURL: "https://x", Enabled: true, CreatedBy: 1}
	if err := db.Create(&tpl).Error; err != nil {
		t.Fatal(err)
	}
	a := m8bFullGroup(t, db, -100, up.ID, tpl.ID)
	b := m8bFullGroup(t, db, -200, up.ID, tpl.ID)
	beforeA := m8bSnapshot(t, db, a)
	beforeB := m8bSnapshot(t, db, b)
	for _, k := range []string{"folders", "blueprints", "versions", "records", "labels", "refs", "logs", "upstreams", "admins", "usage", "quotas", "allowlist", "requests", "exports", "grants"} {
		if beforeA.counts[k] == 0 {
			t.Fatalf("fixture has no %s", k)
		}
	}

	ids, err := store.ListGroupBlueprintIDs(ctx, db, a.gid)
	if err != nil || !reflect.DeepEqual(ids, a.bpIDs) {
		t.Fatalf("blueprint ids %v %v, want %v", ids, err, a.bpIDs)
	}

	at := now.Add(48 * time.Hour)
	if err := db.Transaction(func(tx *gorm.DB) error { return store.PurgeGroupContent(ctx, tx, a.gid, at) }); err != nil {
		t.Fatal(err)
	}
	after := m8bSnapshot(t, db, a)
	t.Run("#6 deleted", func(t *testing.T) {
		for _, k := range []string{"folders", "blueprints", "versions", "records", "labels", "refs", "logs", "upstreams", "admins", "exports", "grants"} {
			if after.counts[k] != 0 {
				t.Errorf("%s left: %d", k, after.counts[k])
			}
		}
		for _, k := range []string{"usage", "quotas", "allowlist", "requests"} {
			if after.counts[k] != beforeA.counts[k] {
				t.Errorf("%s changed: %d -> %d", k, beforeA.counts[k], after.counts[k])
			}
		}
	})
	t.Run("#6 group row", func(t *testing.T) {
		g := after.group
		if g.DeleteServiceMessages != "[]" || g.MuteChannelAsBan || g.LLMUpstreamDelegation || g.RecordExportDelegation || g.RetentionRecords != nil || g.RetentionDays != nil ||
			g.AdminsSyncedAt != nil || g.PurgedAt == nil || !g.PurgedAt.Equal(at) {
			t.Fatalf("reset = %+v", g)
		}
		want := beforeA.group
		want.DeleteServiceMessages, want.MuteChannelAsBan, want.LLMUpstreamDelegation, want.RecordExportDelegation = "[]", false, false, false
		want.RetentionRecords, want.RetentionDays, want.AdminsSyncedAt, want.PurgedAt = nil, nil, nil, g.PurgedAt
		want.UpdatedAt = g.UpdatedAt
		want.ServiceBotKind, want.ServiceBotID, want.ServiceBotEpoch, want.ServiceBotDownSince = store.ServiceBotKindNone, nil, want.ServiceBotEpoch+1, nil
		if g.UnboundAt == nil || !g.UnboundAt.Equal(at) {
			t.Fatalf("unbound_at = %v", g.UnboundAt)
		}
		want.UnboundReason, want.UnboundAt = m8bStrp("group_purged"), g.UnboundAt
		want.ServiceBotDelegation, want.SendNodesDelegation = false, false
		if !reflect.DeepEqual(g, want) {
			t.Fatalf("untouched columns changed:\n got %+v\nwant %+v", g, want)
		}
	})
	t.Run("user bot idle", func(t *testing.T) {
		b, err := store.GetUserBot(ctx, db, 100)
		if err != nil || b.IdleSince == nil || !b.IdleSince.Equal(at) {
			t.Fatalf("bot %+v %v", b, err)
		}
	})
	t.Run("exports revoked", func(t *testing.T) {
		if n := m8bCount(t, db, &store.RecordExport{}, "group_id = ? AND purge = ? AND status = ?", a.gid, true, store.RecordExportCanceled); n != beforeA.counts["exports"] {
			t.Fatalf("revoked exports = %d, want %d", n, beforeA.counts["exports"])
		}
	})
	t.Run("#7 other group", func(t *testing.T) {
		if got := m8bSnapshot(t, db, b); !reflect.DeepEqual(got, beforeB) {
			t.Fatalf("other group changed:\n got %+v\nwant %+v", got, beforeB)
		}
	})
}

func TestListPurgeCandidates(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	line := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	mk := func(chat int64, status string, left, purged *time.Time) int64 {
		g := store.Group{ChatID: chat, Title: "g", Type: "supergroup", BotStatus: status, JoinedAt: line, LeftAt: left, PurgedAt: purged}
		if err := db.Create(&g).Error; err != nil {
			t.Fatal(err)
		}
		return g.ID
	}
	early, late := line.Add(-time.Hour), line.Add(time.Hour)
	due := mk(-1, store.BotStatusLeft, &early, nil)
	mk(-2, store.BotStatusLeft, &late, nil)
	mk(-3, store.BotStatusPresent, &early, nil)
	mk(-4, store.BotStatusLeft, &early, m8bTimep(early.Add(time.Minute)))
	again := mk(-5, store.BotStatusLeft, &early, m8bTimep(early.Add(-time.Minute)))
	mk(-6, store.BotStatusLeft, nil, nil)
	gs, err := store.ListPurgeCandidates(ctx, db, line)
	if err != nil {
		t.Fatal(err)
	}
	var got []int64
	for _, g := range gs {
		got = append(got, g.ID)
	}
	if !reflect.DeepEqual(got, []int64{due, again}) {
		t.Fatalf("candidates %v, want %v", got, []int64{due, again})
	}
}

func TestGroupKVPurge(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	a := newGroup(t, db, -1)
	b := newGroup(t, db, -2)
	limit, rate, burst := 50, -1, -1
	a.KVItemLimit, a.KVRate, a.KVBurst, a.KVDisabled = &limit, &rate, &burst, true
	if err := store.UpdateGroup(ctx, db, a, "kv_item_limit", "kv_rate", "kv_burst", "kv_disabled"); err != nil {
		t.Fatal(err)
	}
	for _, gid := range []int64{a.ID, b.ID} {
		gkvPut(t, db, gid, "k", "string", 1, nil)
		gkvPut(t, db, gid, "s", "set", 2, nil, "x", "y")
	}
	gkvTx(t, db, func(tx *gorm.DB) error { return store.PurgeGroupContent(ctx, tx, a.ID, gkvNow) })
	for _, m := range []any{&store.GroupKVItem{}, &store.GroupKVKey{}, &store.GroupKVStats{}} {
		if n := gkvCount(t, db, m, a.ID); n != 0 {
			t.Errorf("%T left %d", m, n)
		}
	}
	if gkvCount(t, db, &store.GroupKVKey{}, b.ID) != 2 || gkvCount(t, db, &store.GroupKVItem{}, b.ID) != 2 || gkvStats(t, db, b.ID).Items != 3 {
		t.Error("other group touched")
	}
	g, err := store.GetGroup(ctx, db, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if g.KVItemLimit == nil || *g.KVItemLimit != 50 || g.KVRate == nil || *g.KVRate != -1 || g.KVBurst == nil || *g.KVBurst != -1 || !g.KVDisabled {
		t.Errorf("kv columns reset: %+v", g)
	}
}
