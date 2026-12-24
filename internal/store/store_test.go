package store_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/madousho-ai/rulegram/internal/config"
	"github.com/madousho-ai/rulegram/internal/store"
	"github.com/madousho-ai/rulegram/internal/testutil"
)

func ptr(s string) *string { return &s }

func TestUpsertUser(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)

	u1, err := store.UpsertUserByTelegramID(ctx, db, store.Profile{
		TelegramID: 42, Username: ptr("alice"), DisplayName: "Alice A", LanguageCode: ptr("en"),
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if u1.ID == 0 || !u1.FirstLoginAt.Equal(u1.LastLoginAt) {
		t.Fatalf("insert path: %+v", u1)
	}

	time.Sleep(5 * time.Millisecond)
	u2, err := store.UpsertUserByTelegramID(ctx, db, store.Profile{TelegramID: 42, DisplayName: "Alice"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	var got store.User
	if err := db.First(&got, u1.ID).Error; err != nil {
		t.Fatal(err)
	}
	if u2.ID != u1.ID || got.Username != nil || got.LanguageCode != nil || got.DisplayName != "Alice" {
		t.Errorf("update path did not write zero values: %+v", got)
	}
	if !got.FirstLoginAt.Equal(u1.FirstLoginAt) || !got.LastLoginAt.After(u1.LastLoginAt) {
		t.Errorf("login times: first %v→%v last %v→%v", u1.FirstLoginAt, got.FirstLoginAt, u1.LastLoginAt, got.LastLoginAt)
	}
	var n int64
	db.Model(&store.User{}).Count(&n)
	if n != 1 {
		t.Errorf("users = %d, want 1", n)
	}
}

func newSession(id string, userID int64, token string, lastUsed time.Time) *store.Session {
	h := sha256.Sum256([]byte(token))
	return &store.Session{
		ID: id, TokenHash: h[:], UserID: userID,
		LastUsedAt: lastUsed, ExpiresAt: lastUsed.Add(30 * 24 * time.Hour),
		IP: "203.0.113.1", UserAgent: "ua", Browser: "Chrome · Windows",
	}
}

func hash(token string) []byte { h := sha256.Sum256([]byte(token)); return h[:] }

func TestSessions(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	now := time.Now().UTC()

	alice, err := store.UpsertUserByTelegramID(ctx, db, store.Profile{TelegramID: 1, DisplayName: "Alice"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	bob, err := store.UpsertUserByTelegramID(ctx, db, store.Profile{TelegramID: 2, DisplayName: "Bob"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	for _, s := range []*store.Session{
		newSession("a1", alice.ID, "tok-a1", now.Add(-2*time.Hour)),
		newSession("a2", alice.ID, "tok-a2", now.Add(-time.Hour)),
		newSession("b1", bob.ID, "tok-b1", now),
	} {
		if err := store.CreateSession(ctx, db, s); err != nil {
			t.Fatal(err)
		}
	}
	expired := newSession("a3", alice.ID, "tok-a3", now.Add(-31*24*time.Hour))
	if err := store.CreateSession(ctx, db, expired); err != nil {
		t.Fatal(err)
	}

	t.Run("find active with user", func(t *testing.T) {
		s, err := store.FindActiveSessionByTokenHash(ctx, db, hash("tok-a1"), now)
		if err != nil {
			t.Fatal(err)
		}
		if s.ID != "a1" || s.User.TelegramID != 1 {
			t.Errorf("got %+v", s)
		}
	})

	t.Run("expired not returned", func(t *testing.T) {
		_, err := store.FindActiveSessionByTokenHash(ctx, db, hash("tok-a3"), now)
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("touch and list order", func(t *testing.T) {
		if err := store.TouchSession(ctx, db, "a1", now, now.Add(30*24*time.Hour)); err != nil {
			t.Fatal(err)
		}
		list, err := store.ListSessionsByUser(ctx, db, alice.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 3 || list[0].ID != "a1" || list[1].ID != "a2" || list[2].ID != "a3" {
			ids := []string{}
			for _, s := range list {
				ids = append(ids, s.ID)
			}
			t.Errorf("order = %v", ids)
		}
	})

	t.Run("delete expired", func(t *testing.T) {
		n, err := store.DeleteExpiredSessions(ctx, db, now)
		if err != nil || n != 1 {
			t.Errorf("n=%d err=%v", n, err)
		}
	})

	t.Run("delete scoped to user", func(t *testing.T) {
		if n, err := store.DeleteSession(ctx, db, "b1", alice.ID); err != nil || n != 0 {
			t.Errorf("cross-user delete n=%d err=%v", n, err)
		}
		if n, err := store.DeleteSession(ctx, db, "a2", alice.ID); err != nil || n != 1 {
			t.Errorf("n=%d err=%v", n, err)
		}
	})

	t.Run("delete by token hash", func(t *testing.T) {
		if n, err := store.DeleteSessionByTokenHash(ctx, db, hash("tok-a1")); err != nil || n != 1 {
			t.Errorf("n=%d err=%v", n, err)
		}
	})

	t.Run("delete by user", func(t *testing.T) {
		if err := store.CreateSession(ctx, db, newSession("a4", alice.ID, "tok-a4", now)); err != nil {
			t.Fatal(err)
		}
		if n, err := store.DeleteSessionsByUser(ctx, db, alice.ID); err != nil || n != 1 {
			t.Errorf("n=%d err=%v", n, err)
		}
	})

	t.Run("delete by telegram id", func(t *testing.T) {
		if err := store.CreateSession(ctx, db, newSession("a5", alice.ID, "tok-a5", now)); err != nil {
			t.Fatal(err)
		}
		if err := store.CreateSession(ctx, db, newSession("b2", bob.ID, "tok-b2", now)); err != nil {
			t.Fatal(err)
		}
		if n, err := store.DeleteSessionsByTelegramID(ctx, db, alice.TelegramID); err != nil || n != 1 {
			t.Errorf("n=%d err=%v", n, err)
		}
		var left int64
		db.Model(&store.Session{}).Where("user_id = ?", bob.ID).Count(&left)
		if left != 2 {
			t.Errorf("bob sessions = %d, want b1 and b2", left)
		}
	})

	t.Run("cascade on user delete", func(t *testing.T) {
		if err := db.Delete(&store.User{}, bob.ID).Error; err != nil {
			t.Fatal(err)
		}
		var n int64
		db.Model(&store.Session{}).Where("user_id = ?", bob.ID).Count(&n)
		if n != 0 {
			t.Errorf("sessions left = %d", n)
		}
	})
}

func TestOpenSQLiteCreatesDir(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "rulegram.db")
	db, err := store.Open(config.Database{Driver: "sqlite", DSN: path})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	_ = sqlDB.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestOpenMigratesTokenQuotas(t *testing.T) {
	cfg := config.Database{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "rulegram.db")}
	db, err := store.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	g := store.Group{ChatID: -1, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: now}
	tok, calls := "tokens", "calls"
	mk := func(name, unit string, limit int64) store.LLMUpstream {
		u := store.LLMUpstream{Name: name, Protocol: store.ProtocolOpenAI, BaseURL: "https://u", QuotaUnit: &unit, QuotaPeriod: ptr("week"), QuotaLimit: &limit, CreatedBy: 1, UpdatedBy: 1}
		return u
	}
	ut, uc := mk("t", tok, 500), mk("c", calls, 3)
	for _, v := range []any{&g, &ut, &uc} {
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	ex := store.LLMUpstreamGroupQuota{LLMUpstreamID: ut.ID, GroupID: g.ID, QuotaUnit: &tok, QuotaPeriod: ptr("month"), QuotaLimit: i64(9), UpdatedBy: 1, UpdatedAt: now}
	if err := db.Create(&ex).Error; err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	_ = sqlDB.Close()

	db, err = store.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	var gotT, gotC store.LLMUpstream
	db.Take(&gotT, ut.ID)
	db.Take(&gotC, uc.ID)
	if gotT.QuotaLimit != nil || *gotT.QuotaInputTokens != 500 || *gotT.QuotaOutputTokens != 500 || *gotT.QuotaCacheTokens != -1 {
		t.Fatalf("tokens row = %+v", gotT)
	}
	if *gotC.QuotaLimit != 3 || gotC.QuotaInputTokens != nil {
		t.Fatalf("calls row = %+v", gotC)
	}
	var gotEx store.LLMUpstreamGroupQuota
	db.Take(&gotEx, "llm_upstream_id = ?", ut.ID)
	if gotEx.QuotaLimit != nil || *gotEx.QuotaInputTokens != 9 || *gotEx.QuotaOutputTokens != 9 || *gotEx.QuotaCacheTokens != -1 {
		t.Fatalf("exception = %+v", gotEx)
	}
}

func TestOpenSeedsDefaultTemplatesOnce(t *testing.T) {
	cfg := config.Database{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "rulegram.db")}
	open := func() *gorm.DB {
		t.Helper()
		db, err := store.Open(cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if sqlDB, err := db.DB(); err == nil {
				_ = sqlDB.Close()
			}
		})
		return db
	}
	db := open()
	var got []store.LLMUpstreamTemplate
	if err := db.Order("id").Find(&got).Error; err != nil {
		t.Fatal(err)
	}
	if len(got) != len(store.DefaultTemplates) {
		t.Fatalf("templates = %+v", got)
	}
	for i, w := range store.DefaultTemplates {
		if g := got[i]; g.Name != w.Name || g.Protocol != w.Protocol || g.BaseURL != w.BaseURL || !g.Enabled {
			t.Fatalf("template %d = %+v", i, g)
		}
	}
	or := map[string]string{}
	for _, g := range got {
		if g.BaseURL == "https://openrouter.ai/api/v1" {
			or[g.Name] = g.Protocol
		}
	}
	if len(or) != 2 || or["OpenRouter"] != store.ProtocolOpenRouterLLM || or["OpenRouter Decisions"] != store.ProtocolOpenRouterDecisions {
		t.Fatalf("openrouter templates = %v", or)
	}

	if err := db.Delete(&store.LLMUpstreamTemplate{}, got[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	_ = sqlDB.Close()
	var n int64
	if err := open().Model(&store.LLMUpstreamTemplate{}).Count(&n).Error; err != nil || n != int64(len(store.DefaultTemplates)-1) {
		t.Fatalf("after reopen: %d %v", n, err)
	}
}

func TestLLMUpstreamTables(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t).WithContext(ctx)
	now := time.Now().UTC()

	g1 := store.Group{ChatID: -1001, Title: "g1", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: now}
	g2 := store.Group{ChatID: -1002, Title: "g2", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: now}
	if err := db.Create(&g1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&g2).Error; err != nil {
		t.Fatal(err)
	}

	ch := store.LLMUpstream{Name: "p", Protocol: store.ProtocolOpenAI, BaseURL: "https://x", Enabled: true, CreatedBy: 1, UpdatedBy: 1}
	if err := db.Create(&ch).Error; err != nil {
		t.Fatal(err)
	}
	dup := store.LLMUpstream{Name: "p", Protocol: store.ProtocolJev, BaseURL: "https://y", Enabled: true, CreatedBy: 1, UpdatedBy: 1}
	if err := store.Translate(db.Create(&dup).Error); !errors.Is(err, store.ErrDuplicate) {
		t.Fatalf("duplicate LLM upstream: %v", err)
	}
	m := store.LLMUpstreamPreset{LLMUpstreamID: ch.ID, DisplayName: "m", ModelID: "gpt", ExtraParams: "{}", CreatedBy: 1}
	if err := db.Create(&m).Error; err != nil {
		t.Fatal(err)
	}
	tpl := store.LLMUpstreamTemplate{Name: "t", Protocol: store.ProtocolAnthropic, BaseURL: "https://z", Enabled: true, CreatedBy: 1, UpdatedBy: 1}
	if err := db.Create(&tpl).Error; err != nil {
		t.Fatal(err)
	}

	gc := func(groupID, templateID int64, name string) error {
		return store.Translate(db.Create(&store.GroupLLMUpstream{
			GroupID: groupID, TemplateID: templateID, Name: name, KeyCiphertext: []byte{0}, CreatedBy: 1, UpdatedBy: 1,
		}).Error)
	}
	if err := gc(g1.ID, tpl.ID, "a"); err != nil {
		t.Fatal(err)
	}
	if err := gc(g1.ID, tpl.ID, "a"); !errors.Is(err, store.ErrDuplicate) {
		t.Fatalf("same group same name: %v", err)
	}
	if err := gc(g2.ID, tpl.ID, "a"); err != nil {
		t.Fatalf("other group same name: %v", err)
	}
	if err := gc(g1.ID, tpl.ID+999, "b"); !errors.Is(err, store.ErrForeignKey) {
		t.Fatalf("missing template: %v", err)
	}

	in := int64(3)
	u := store.UsageRecord{At: now, GroupID: g1.ID, LLMUpstreamKind: store.LLMUpstreamKindGroup, LLMUpstreamID: 1, RequestedModel: "gpt",
		KeyType: store.LLMUpstreamKindGroup, InputTokens: &in, DurationMS: 12, Outcome: store.OutcomeOK}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	var got store.UsageRecord
	if err := db.First(&got, u.ID).Error; err != nil || got.InputTokens == nil || *got.InputTokens != 3 || got.OutputTokens != nil {
		t.Fatalf("usage read: %+v %v", got, err)
	}
	var gotM store.LLMUpstreamPreset
	if err := db.First(&gotM, m.ID).Error; err != nil || gotM.ExtraParams != "{}" {
		t.Fatalf("model read: %+v %v", gotM, err)
	}

	if err := db.Delete(&store.Group{}, g1.ID).Error; err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Model(&store.GroupLLMUpstream{}).Where("group_id = ?", g1.ID).Count(&n)
	if n != 0 {
		t.Fatalf("group_llm_upstreams after group delete = %d", n)
	}
	db.Model(&store.GroupLLMUpstream{}).Count(&n)
	if n != 1 {
		t.Fatalf("remaining group_llm_upstreams = %d", n)
	}
}

func TestAddLLMUpstreamDelegationToNonEmptyGroups(t *testing.T) {
	db := testutil.OpenTestDB(t)
	m := db.Migrator()
	if err := m.DropColumn(&store.Group{}, "llm_upstream_delegation"); err != nil {
		t.Fatal(err)
	}
	if m.HasColumn(&store.Group{}, "llm_upstream_delegation") {
		t.Fatal("column not dropped")
	}
	now := time.Now().UTC()
	if err := db.Exec("INSERT INTO groups (chat_id, title, type, bot_status, joined_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		-42, "old", "supergroup", store.BotStatusPresent, now, now, now).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&store.Group{}); err != nil {
		t.Fatal(err)
	}
	var g store.Group
	if err := db.Where("chat_id = ?", -42).First(&g).Error; err != nil {
		t.Fatal(err)
	}
	if g.LLMUpstreamDelegation {
		t.Fatal("old row llm_upstream_delegation = true")
	}
}

type blueprintFixture struct {
	group  store.Group
	folder store.BlueprintFolder
	bp     store.Blueprint
	v1, v2 store.BlueprintVersion
}

func newBlueprintFixture(t *testing.T, db *gorm.DB, chatID int64) blueprintFixture {
	t.Helper()
	now := time.Now().UTC()
	f := blueprintFixture{group: store.Group{ChatID: chatID, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: now}}
	if err := db.Create(&f.group).Error; err != nil {
		t.Fatal(err)
	}
	yes := true
	f.folder = store.BlueprintFolder{GroupID: f.group.ID, Name: "default", Enabled: true, IsDefault: &yes, CreatedBy: 1}
	if err := db.Create(&f.folder).Error; err != nil {
		t.Fatal(err)
	}
	f.bp = store.Blueprint{GroupID: f.group.ID, FolderID: f.folder.ID, Name: "bp", Event: store.EventMessage, Enabled: true,
		OnFailure: store.OnFailureContinue, CurrentVersion: 2, SourceConfig: "{}", CreatedBy: 1}
	if err := db.Create(&f.bp).Error; err != nil {
		t.Fatal(err)
	}
	f.v1 = store.BlueprintVersion{BlueprintID: f.bp.ID, GroupID: f.group.ID, Version: 1, Graph: "{}", SavedBy: 1, SavedAt: now, ReplacedAt: &now}
	f.v2 = store.BlueprintVersion{BlueprintID: f.bp.ID, GroupID: f.group.ID, Version: 2, Graph: "{}", SavedBy: 1, SavedAt: now}
	if err := db.Create(&f.v1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&f.v2).Error; err != nil {
		t.Fatal(err)
	}
	rec := store.ExecutionRecord{GroupID: f.group.ID, BlueprintID: f.bp.ID, BlueprintName: f.bp.Name, VersionID: f.v2.ID,
		Event: store.EventMessage, Trigger: store.TriggerAuto, TaskID: "task", Summary: "{}", Trace: "{}"}
	if err := db.Create(&rec).Error; err != nil {
		t.Fatal(err)
	}
	return f
}

func TestBlueprintFolderDefaultUnique(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := newBlueprintFixture(t, db, -100)
	for _, name := range []string{"a", "b"} {
		if err := db.Create(&store.BlueprintFolder{GroupID: f.group.ID, Name: name, Enabled: true, CreatedBy: 1}).Error; err != nil {
			t.Fatalf("non-default folder %s: %v", name, err)
		}
	}
	yes := true
	err := db.Transaction(func(tx *gorm.DB) error {
		return tx.Create(&store.BlueprintFolder{GroupID: f.group.ID, Name: "c", Enabled: true, IsDefault: &yes, CreatedBy: 1}).Error
	})
	if !errors.Is(store.Translate(err), store.ErrDuplicate) {
		t.Fatalf("second default folder: %v", err)
	}
}

func TestBlueprintVersionForeignKey(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := newBlueprintFixture(t, db, -100)
	err := db.Transaction(func(tx *gorm.DB) error {
		return tx.Exec("DELETE FROM blueprint_versions WHERE id = ?", f.v2.ID).Error
	})
	if !errors.Is(store.Translate(err), store.ErrForeignKey) {
		t.Fatalf("delete referenced version: %v", err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return tx.Exec("DELETE FROM blueprint_versions WHERE id = ?", f.v1.ID).Error
	}); err != nil {
		t.Fatalf("delete unreferenced version: %v", err)
	}
}

func TestGroupDeleteCascadesBlueprints(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := newBlueprintFixture(t, db, -100)
	other := newBlueprintFixture(t, db, -200)
	if err := db.Transaction(func(tx *gorm.DB) error {
		return tx.Delete(&store.Group{}, f.group.ID).Error
	}); err != nil {
		t.Fatalf("delete group: %v", err)
	}
	for _, m := range []any{&store.BlueprintFolder{}, &store.Blueprint{}, &store.BlueprintVersion{}, &store.ExecutionRecord{}} {
		var n, rest int64
		if err := db.Model(m).Where("group_id = ?", f.group.ID).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(m).Where("group_id = ?", other.group.ID).Count(&rest).Error; err != nil {
			t.Fatal(err)
		}
		if n != 0 || rest == 0 {
			t.Errorf("%T: deleted group rows = %d, other group rows = %d", m, n, rest)
		}
	}
}

func TestAddGroupLimitColumnsToNonEmptyGroups(t *testing.T) {
	db := testutil.OpenTestDB(t)
	m := db.Migrator()
	for _, col := range []string{"blueprint_limit", "llm_upstream_limit"} {
		if err := m.DropColumn(&store.Group{}, col); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	if err := db.Exec("INSERT INTO groups (chat_id, title, type, bot_status, joined_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		-42, "old", "supergroup", store.BotStatusPresent, now, now, now).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&store.Group{}); err != nil {
		t.Fatal(err)
	}
	for _, col := range []string{"blueprint_limit", "llm_upstream_limit"} {
		if !m.HasColumn(&store.Group{}, col) {
			t.Fatalf("column %s missing", col)
		}
	}
	var g store.Group
	if err := db.Where("chat_id = ?", -42).First(&g).Error; err != nil {
		t.Fatal(err)
	}
	if g.BlueprintLimit != nil || g.LLMUpstreamLimit != nil {
		t.Fatalf("old row limits = %v, %v", g.BlueprintLimit, g.LLMUpstreamLimit)
	}
}

func TestBlueprintGroupLimit(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	n, err := store.GetBlueprintGroupLimit(ctx, db)
	if err != nil || n != store.DefaultBlueprintGroupLimit {
		t.Fatalf("default = %d, %v", n, err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return store.SetBlueprintGroupLimit(ctx, tx, 25, 1, time.Now().UTC())
	}); err != nil {
		t.Fatal(err)
	}
	if n, err = store.GetBlueprintGroupLimit(ctx, db); err != nil || n != 25 {
		t.Fatalf("after set = %d, %v", n, err)
	}
}

func TestActionLogTableAndGroupSettingDefaults(t *testing.T) {
	db := testutil.OpenTestDB(t)
	m := db.Migrator()
	if !m.HasTable(&store.ActionLog{}) {
		t.Fatal("action_logs missing")
	}
	for _, idx := range []string{"idx_action_logs_group", "idx_action_logs_action", "idx_action_logs_result", "idx_action_logs_permission"} {
		if !m.HasIndex(&store.ActionLog{}, idx) {
			t.Errorf("index %s missing", idx)
		}
	}
	if !m.HasIndex(&store.ExecutionRecord{}, "idx_execution_records_task") {
		t.Error("idx_execution_records_task missing")
	}
	if !m.HasColumn(&store.GroupAdmin{}, "username") {
		t.Error("group_admins.username missing")
	}
	for _, col := range []string{"delete_service_messages", "mute_channel_as_ban"} {
		if err := m.DropColumn(&store.Group{}, col); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	if err := db.Exec("INSERT INTO groups (chat_id, title, type, bot_status, joined_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		-43, "old", "supergroup", store.BotStatusPresent, now, now, now).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&store.Group{}); err != nil {
		t.Fatal(err)
	}
	var g store.Group
	if err := db.Where("chat_id = ?", -43).First(&g).Error; err != nil {
		t.Fatal(err)
	}
	if g.DeleteServiceMessages != "[]" || g.MuteChannelAsBan {
		t.Fatalf("old row = %q, %v", g.DeleteServiceMessages, g.MuteChannelAsBan)
	}
}

func TestMaterialsTables(t *testing.T) {
	db := testutil.OpenTestDB(t)
	m := db.Migrator()
	for _, tbl := range []any{&store.ExecutionRecordLabel{}, &store.PoolImage{}, &store.ImageRef{}, &store.OversizeMark{}} {
		if !m.HasTable(tbl) {
			t.Errorf("%T table missing", tbl)
		}
	}
	for _, c := range []struct {
		model any
		idx   string
	}{
		{&store.ExecutionRecordLabel{}, "idx_record_labels_group"},
		{&store.PoolImage{}, "idx_pool_images_put"},
		{&store.ImageRef{}, "idx_pool_image_refs_group_key"},
		{&store.ImageRef{}, "idx_pool_image_refs_key"},
		{&store.ImageRef{}, "idx_pool_image_refs_expires"},
		{&store.OversizeMark{}, "idx_pool_oversize_expires"},
	} {
		if !m.HasIndex(c.model, c.idx) {
			t.Errorf("index %s missing", c.idx)
		}
	}
	for _, c := range []struct {
		model any
		col   string
	}{
		{&store.UsageRecord{}, "source"},
		{&store.LLMUpstream{}, "allow_images"},
		{&store.GroupLLMUpstream{}, "allow_images"},
	} {
		if !m.HasColumn(c.model, c.col) {
			t.Errorf("%T column %s missing", c.model, c.col)
		}
	}
}

func TestOpenDropsOldImageTables(t *testing.T) {
	db := testutil.OpenTestDB(t)
	for _, q := range []string{
		"CREATE TABLE stored_images (hash varchar(64) PRIMARY KEY)",
		"CREATE TABLE image_refs (id bigint PRIMARY KEY, hash varchar(64) NOT NULL, record_id bigint REFERENCES execution_records(id) ON DELETE CASCADE)",
		"INSERT INTO stored_images (hash) VALUES ('aa')",
		"INSERT INTO image_refs (id, hash) VALUES (1, 'aa')",
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Database{Driver: db.Dialector.Name()}
	switch d := db.Dialector.(type) {
	case *sqlite.Dialector:
		cfg.DSN = d.DSN
	case *postgres.Dialector:
		cfg.DSN = d.DSN
	default:
		t.Fatalf("dialector %T", d)
	}
	again, err := store.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := again.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	for name, want := range map[string]bool{"image_refs": false, "stored_images": false, "pool_images": true, "pool_image_refs": true, "pool_oversize_marks": true} {
		if got := again.Migrator().HasTable(name); got != want {
			t.Errorf("table %s present = %v, want %v", name, got, want)
		}
	}
}

var grantColumns = []string{"grant_references", "grant_public_pages", "grant_images", "grant_personal_channel", "grant_image_storage"}

func TestAddGrantColumnsAndUsageSourceToExistingRows(t *testing.T) {
	db := testutil.OpenTestDB(t)
	m := db.Migrator()
	for _, col := range grantColumns {
		if err := m.DropColumn(&store.Group{}, col); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.DropColumn(&store.UsageRecord{}, "source"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := db.Exec("INSERT INTO groups (chat_id, title, type, bot_status, joined_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		-42, "old", "supergroup", store.BotStatusPresent, now, now, now).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO usage_records (at, group_id, llm_upstream_kind, llm_upstream_id, requested_model, key_type, duration_ms, outcome) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		now, 1, "root", 1, "m", "root", 10, "ok").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&store.Group{}, &store.UsageRecord{}); err != nil {
		t.Fatal(err)
	}
	var g store.Group
	if err := db.Where("chat_id = ?", -42).First(&g).Error; err != nil {
		t.Fatal(err)
	}
	if g.GrantReferences != nil || g.GrantPublicPages != nil || g.GrantImages != nil || g.GrantPersonalChannel != nil || g.GrantImageStorage != nil {
		t.Fatalf("old row grants not null: %+v", g)
	}
	var u store.UsageRecord
	if err := db.First(&u).Error; err != nil {
		t.Fatal(err)
	}
	if u.Source != "blueprint" {
		t.Fatalf("old usage source = %q", u.Source)
	}
}

func TestAddRetentionColumnsToExistingRows(t *testing.T) {
	db := testutil.OpenTestDB(t)
	m := db.Migrator()
	cols := []string{"retention_cap_records", "retention_cap_days", "retention_records", "retention_days", "purged_at"}
	for _, col := range cols {
		if err := m.DropColumn(&store.Group{}, col); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	if err := db.Exec("INSERT INTO groups (chat_id, title, type, bot_status, joined_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		-42, "old", "supergroup", store.BotStatusPresent, now, now, now).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&store.Group{}); err != nil {
		t.Fatal(err)
	}
	for _, col := range cols {
		if !m.HasColumn(&store.Group{}, col) {
			t.Fatalf("column %s missing", col)
		}
	}
	var g store.Group
	if err := db.Where("chat_id = ?", -42).First(&g).Error; err != nil {
		t.Fatal(err)
	}
	if g.RetentionCapRecords != nil || g.RetentionCapDays != nil || g.RetentionRecords != nil || g.RetentionDays != nil || g.PurgedAt != nil {
		t.Fatalf("old row retention columns not null: %+v", g)
	}
}

func TestLabelsAndImageRefsCascade(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := newBlueprintFixture(t, db, -100)
	var rec store.ExecutionRecord
	if err := db.Where("group_id = ?", f.group.ID).First(&rec).Error; err != nil {
		t.Fatal(err)
	}
	h := strings.Repeat("ab", 32)
	exp := time.Now().UTC().Add(24 * time.Hour)
	for _, row := range []any{
		&store.ExecutionRecordLabel{RecordID: rec.ID, GroupID: f.group.ID, Label: "spam", Position: 0},
		&store.ExecutionRecordLabel{RecordID: rec.ID, GroupID: f.group.ID, Label: "Spam", Position: 1},
		&store.PoolImage{Key: h, Bytes: 1, Width: 1, Height: 1, PutAt: time.Now().UTC()},
		&store.ImageRef{GroupID: f.group.ID, Key: h, Strong: true, RecordID: &rec.ID},
		&store.ImageRef{GroupID: f.group.ID, Key: h, RecordID: &rec.ID},
		&store.ImageRef{GroupID: f.group.ID, Key: h, Strong: true, ExpiresAt: &exp},
		&store.ImageRef{GroupID: f.group.ID, Key: h, ExpiresAt: &exp},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("%T: %v", row, err)
		}
	}
	count := func(model any) int64 {
		var n int64
		if err := db.Model(model).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return tx.Delete(&store.ExecutionRecord{}, rec.ID).Error }); err != nil {
		t.Fatal(err)
	}
	if n := count(&store.ExecutionRecordLabel{}); n != 0 {
		t.Errorf("labels after record delete = %d", n)
	}
	if n := count(&store.ImageRef{}); n != 2 {
		t.Errorf("image refs after record delete = %d, want 2", n)
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return tx.Delete(&store.Group{}, f.group.ID).Error }); err != nil {
		t.Fatal(err)
	}
	if n := count(&store.ImageRef{}); n != 0 {
		t.Errorf("image refs after group delete = %d", n)
	}
	if n := count(&store.PoolImage{}); n != 1 {
		t.Errorf("pool images after group delete = %d, want 1", n)
	}
}

func TestGetSettings(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	now := time.Now().UTC()
	for k, v := range map[string]string{"t.a": "1", "t.b": "2", "t.other": "x"} {
		if err := store.PutSetting(ctx, db, k, v, 1, now); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.GetSettings(ctx, db, "t.a", "t.b", "t.missing")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["t.a"] != "1" || got["t.b"] != "2" {
		t.Fatalf("got %v", got)
	}
}

var llmUpstreamLimitColumns = []string{"timeout_ms", "max_retries", "retry_backoff_ms", "max_concurrency", "per_minute", "quota_unit", "quota_period", "quota_limit"}

var groupLLMUpstreamLimitColumns = []string{"timeout_ms", "max_retries", "retry_backoff_ms"}

func TestAddLimitColumnsToExistingRows(t *testing.T) {
	db := testutil.OpenTestDB(t)
	m := db.Migrator()
	for _, col := range llmUpstreamLimitColumns {
		if err := m.DropColumn(&store.LLMUpstream{}, col); err != nil {
			t.Fatal(err)
		}
	}
	for _, col := range groupLLMUpstreamLimitColumns {
		if err := m.DropColumn(&store.GroupLLMUpstream{}, col); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	if err := db.Exec("INSERT INTO llm_upstreams (name, protocol, base_url, enabled, allow_images, rev, created_by, updated_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		"old", store.ProtocolOpenAI, "https://x", true, false, 0, 1, 1, now, now).Error; err != nil {
		t.Fatal(err)
	}
	g := store.Group{ChatID: -77, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: now}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	tpl := store.LLMUpstreamTemplate{Name: "t", Protocol: store.ProtocolOpenAI, BaseURL: "https://t", Enabled: true, CreatedBy: 1, UpdatedBy: 1}
	if err := db.Create(&tpl).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO group_llm_upstreams (group_id, template_id, name, key_ciphertext, allow_images, created_by, updated_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		g.ID, tpl.ID, "old", []byte{0}, false, 1, 1, now, now).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&store.LLMUpstream{}, &store.GroupLLMUpstream{}); err != nil {
		t.Fatal(err)
	}
	for _, col := range llmUpstreamLimitColumns {
		if !m.HasColumn(&store.LLMUpstream{}, col) {
			t.Errorf("llm_upstreams missing %s", col)
		}
	}
	for _, col := range groupLLMUpstreamLimitColumns {
		if !m.HasColumn(&store.GroupLLMUpstream{}, col) {
			t.Errorf("group_llm_upstreams missing %s", col)
		}
	}
	var u store.LLMUpstream
	if err := db.Where("name = ?", "old").First(&u).Error; err != nil {
		t.Fatal(err)
	}
	if u.TimeoutMS != nil || u.MaxRetries != nil || u.RetryBackoffMS != nil || u.MaxConcurrency != nil || u.PerMinute != nil ||
		u.QuotaUnit != nil || u.QuotaPeriod != nil || u.QuotaLimit != nil {
		t.Fatalf("old llm upstream limits not null: %+v", u)
	}
	var gu store.GroupLLMUpstream
	if err := db.Where("group_id = ?", g.ID).First(&gu).Error; err != nil {
		t.Fatal(err)
	}
	if gu.TimeoutMS != nil || gu.MaxRetries != nil || gu.RetryBackoffMS != nil {
		t.Fatalf("old group llm upstream limits not null: %+v", gu)
	}
}

func TestLLMUpstreamGroupQuotasAndIndexes(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t).WithContext(ctx)
	m := db.Migrator()
	if !m.HasTable("llm_upstream_group_quotas") {
		t.Fatal("missing table llm_upstream_group_quotas")
	}
	if !m.HasIndex(&store.UsageRecord{}, "idx_usage_quota") || !m.HasIndex(&store.UsageRecord{}, "idx_usage_at") {
		t.Fatal("usage_records missing quota indexes")
	}
	if !m.HasIndex(&store.LLMUpstreamGroupQuota{}, "idx_llm_upstream_group_quotas_group") {
		t.Fatal("llm_upstream_group_quotas missing group index")
	}
	now := time.Now().UTC()
	g1 := store.Group{ChatID: -2001, Title: "g1", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: now}
	g2 := store.Group{ChatID: -2002, Title: "g2", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: now}
	for _, g := range []*store.Group{&g1, &g2} {
		if err := db.Create(g).Error; err != nil {
			t.Fatal(err)
		}
	}
	a := store.LLMUpstream{Name: "a", Protocol: store.ProtocolOpenAI, BaseURL: "https://a", Enabled: true, CreatedBy: 1, UpdatedBy: 1}
	b := store.LLMUpstream{Name: "b", Protocol: store.ProtocolOpenAI, BaseURL: "https://b", Enabled: true, CreatedBy: 1, UpdatedBy: 1}
	for _, u := range []*store.LLMUpstream{&a, &b} {
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	limit := int64(500)
	q := func(up, g int64) *store.LLMUpstreamGroupQuota {
		return &store.LLMUpstreamGroupQuota{LLMUpstreamID: up, GroupID: g, QuotaUnit: ptr("calls"), QuotaPeriod: ptr("week"), QuotaLimit: &limit, UpdatedBy: 1, UpdatedAt: now}
	}
	for _, r := range []*store.LLMUpstreamGroupQuota{q(a.ID, g1.ID), q(a.ID, g2.ID), q(b.ID, g1.ID), {LLMUpstreamID: b.ID, GroupID: g2.ID, UpdatedBy: 1, UpdatedAt: now}} {
		if err := db.Create(r).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Translate(db.Create(q(a.ID, g1.ID)).Error); !errors.Is(err, store.ErrDuplicate) {
		t.Fatalf("duplicate quota: %v", err)
	}
	var got store.LLMUpstreamGroupQuota
	if err := db.Where("llm_upstream_id = ? AND group_id = ?", b.ID, g2.ID).First(&got).Error; err != nil ||
		got.QuotaUnit != nil || got.QuotaPeriod != nil || got.QuotaLimit != nil {
		t.Fatalf("null quota read: %+v %v", got, err)
	}
	count := func() int64 {
		var n int64
		db.Model(&store.LLMUpstreamGroupQuota{}).Count(&n)
		return n
	}
	if err := db.Delete(&store.LLMUpstream{}, a.ID).Error; err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 2 {
		t.Fatalf("quotas after llm upstream delete = %d", n)
	}
	if err := db.Delete(&store.Group{}, g1.ID).Error; err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 1 {
		t.Fatalf("quotas after group delete = %d", n)
	}
}

func TestLLMUpstreamLimitColumnsBumpRev(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	a := store.LLMUpstream{Name: "a", Protocol: store.ProtocolOpenAI, BaseURL: "https://a", Enabled: true, CreatedBy: 1, UpdatedBy: 1}
	if err := db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	timeout, retries, backoff, conc, rpm, limit := int64(5000), 2, int64(300), 3, 60, int64(1000)
	set := []func(c *store.LLMUpstream) string{
		func(c *store.LLMUpstream) string { c.TimeoutMS = &timeout; return "TimeoutMS" },
		func(c *store.LLMUpstream) string { c.MaxRetries = &retries; return "MaxRetries" },
		func(c *store.LLMUpstream) string { c.RetryBackoffMS = &backoff; return "RetryBackoffMS" },
		func(c *store.LLMUpstream) string { c.MaxConcurrency = &conc; return "MaxConcurrency" },
		func(c *store.LLMUpstream) string { c.PerMinute = &rpm; return "PerMinute" },
		func(c *store.LLMUpstream) string { c.QuotaUnit = ptr("tokens"); return "QuotaUnit" },
		func(c *store.LLMUpstream) string { c.QuotaPeriod = ptr("month"); return "QuotaPeriod" },
		func(c *store.LLMUpstream) string { c.QuotaLimit = &limit; return "QuotaLimit" },
	}
	for i, f := range set {
		err := tx(t, db, func(tx *gorm.DB) error {
			c, err := store.LockLLMUpstream(ctx, tx, a.ID)
			if err != nil {
				return err
			}
			if err := store.UpdateLLMUpstream(ctx, tx, c, f(c)); err != nil {
				return err
			}
			return store.BumpLLMUpstreamRev(ctx, tx, a.ID)
		})
		if err != nil {
			t.Fatal(err)
		}
		got, err := store.GetLLMUpstream(ctx, db, a.ID)
		if err != nil || got.Rev != int64(i+1) {
			t.Fatalf("step %d rev: %+v %v", i, got, err)
		}
	}
	got, _ := store.GetLLMUpstream(ctx, db, a.ID)
	if *got.TimeoutMS != 5000 || *got.MaxRetries != 2 || *got.RetryBackoffMS != 300 || *got.MaxConcurrency != 3 || *got.PerMinute != 60 ||
		*got.QuotaUnit != "tokens" || *got.QuotaPeriod != "month" || *got.QuotaLimit != 1000 {
		t.Fatalf("limits read back: %+v", got)
	}
}

func TestRecordExportTables(t *testing.T) {
	db := testutil.OpenTestDB(t)
	m := db.Migrator()
	if !m.HasTable(&store.RecordExport{}) || !m.HasTable("record_export_scheduler") {
		t.Fatal("record export tables missing")
	}
	for _, idx := range []string{"idx_record_exports_group", "idx_record_exports_status", "idx_record_exports_cleanup"} {
		if !m.HasIndex(&store.RecordExport{}, idx) {
			t.Errorf("index %s missing", idx)
		}
	}
	var sched []store.RecordExportScheduler
	if err := db.Find(&sched).Error; err != nil || len(sched) != 1 || sched[0].ID != 1 || sched[0].LeaseUntil != nil {
		t.Fatalf("scheduler rows = %+v, %v", sched, err)
	}

	if err := m.DropColumn(&store.Group{}, "record_export_delegation"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := db.Exec("INSERT INTO groups (chat_id, title, type, bot_status, joined_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		-44, "old", "supergroup", store.BotStatusPresent, now, now, now).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&store.Group{}); err != nil {
		t.Fatal(err)
	}
	var g store.Group
	if err := db.Where("chat_id = ?", -44).First(&g).Error; err != nil {
		t.Fatal(err)
	}
	if g.RecordExportDelegation {
		t.Fatal("record_export_delegation defaults to true")
	}

	e := store.RecordExport{GroupID: g.ID, SubmittedAt: now, Filter: "{}", LimitMode: "all", Status: store.RecordExportQueued, CountsTowardLimit: true}
	if err := db.Create(&e).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&store.Group{}, g.ID).Error; err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := db.Model(&store.RecordExport{}).Where("id = ?", e.ID).Count(&n).Error; err != nil || n != 1 {
		t.Fatalf("export row after group delete: %d %v", n, err)
	}
}

func TestOpenInsertsRecordExportSchedulerOnce(t *testing.T) {
	cfg := config.Database{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "rulegram.db")}
	for i := range 2 {
		db, err := store.Open(cfg)
		if err != nil {
			t.Fatal(err)
		}
		var rows []store.RecordExportScheduler
		err = db.Find(&rows).Error
		if err == nil && len(rows) == 1 && rows[0].Generation == 0 {
			err = db.Model(&store.RecordExportScheduler{}).Where("id = 1").Update("generation", 5).Error
		}
		sqlDB, _ := db.DB()
		_ = sqlDB.Close()
		if err != nil || len(rows) != 1 || rows[0].ID != 1 {
			t.Fatalf("scheduler rows = %+v, %v", rows, err)
		}
		if i == 1 && rows[0].Generation != 5 {
			t.Fatalf("reopen reset the scheduler row: %+v", rows[0])
		}
	}
}

func TestGroupKVTables(t *testing.T) {
	db := testutil.OpenTestDB(t)
	m := db.Migrator()
	for name, model := range map[string]any{"group_kv_stats": &store.GroupKVStats{}, "group_kv_keys": &store.GroupKVKey{}, "group_kv_items": &store.GroupKVItem{}} {
		if !m.HasTable(name) || !m.HasTable(model) {
			t.Errorf("table %s missing", name)
		}
	}
	if !m.HasIndex(&store.GroupKVKey{}, "idx_group_kv_keys_expiry") {
		t.Error("idx_group_kv_keys_expiry missing")
	}
}
