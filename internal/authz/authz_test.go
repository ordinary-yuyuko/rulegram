package authz_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-telegram/bot"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
)

const (
	botID  = 999
	rootID = 1
	ownerA = 10
	adminB = 11
)

var (
	tNow         = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	refresh      = 5 * time.Minute
	errNetwork   = errors.New("dial tcp: connection refused")
	errForbidden = fmt.Errorf("%w, Forbidden: bot was kicked from the supergroup chat", bot.ErrorForbidden)
)

type fakeTG struct {
	mu     sync.Mutex
	admins map[int64][]telegram.ChatMember
	errs   map[int64]error
	calls  map[int64]int
	block  chan struct{}
}

func (f *fakeTG) GetChatAdministrators(ctx context.Context, chatID int64) ([]telegram.ChatMember, error) {
	f.mu.Lock()
	f.calls[chatID]++
	block := f.block
	f.mu.Unlock()
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.errs[chatID]; err != nil {
		return nil, err
	}
	return f.admins[chatID], nil
}

func (f *fakeTG) GetMyMembership(context.Context, int64, int64) (bool, error) { return false, nil }
func (f *fakeTG) GetChat(context.Context, int64) (telegram.ChatInfo, error) {
	return telegram.ChatInfo{}, nil
}
func (f *fakeTG) LeaveChat(context.Context, int64) error                { return nil }
func (f *fakeTG) SendGroupMessage(context.Context, int64, string) error { return nil }

func (f *fakeTG) set(chatID int64, err error, members ...telegram.ChatMember) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errs[chatID] = err
	f.admins[chatID] = append([]telegram.ChatMember{{UserID: botID, IsBot: true, Status: "administrator"}}, members...)
}

func (f *fakeTG) count(chatID int64) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[chatID]
}

type env struct {
	db     *gorm.DB
	tg     *fakeTG
	groups *groups.Service
	authz  *authz.Service
	kv     *kv.Store
}

func newEnv(t *testing.T, tweak ...func(*authz.Options)) *env {
	t.Helper()
	db := testdb.Open(t)
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	tg := &fakeTG{admins: map[int64][]telegram.ChatMember{}, errs: map[int64]error{}, calls: map[int64]int{}}
	ks := kv.NewStore(rc)
	gs := groups.New(groups.Options{DB: db, KV: ks, TG: tg, Clock: func() time.Time { return tNow }, BotID: botID, AdminRefresh: refresh, DefaultLocale: "en"})
	o := authz.Options{DB: db, Groups: gs, RootIDs: []int64{rootID}, LoginConcurrency: 2}
	for _, f := range tweak {
		f(&o)
	}
	return &env{db: db, tg: tg, groups: gs, authz: authz.New(o), kv: ks}
}

// seed registers a group; syncedAgo < 0 means never synced.
func (e *env) seed(t *testing.T, chatID int64, status string, syncedAgo time.Duration, admins ...store.GroupAdmin) *store.Group {
	t.Helper()
	g := &store.Group{ChatID: chatID, Title: "G", Type: "supergroup", BotStatus: status, JoinedAt: tNow}
	if syncedAgo >= 0 {
		at := tNow.Add(-syncedAgo)
		g.AdminsSyncedAt = &at
	}
	if err := e.db.Create(g).Error; err != nil {
		t.Fatal(err)
	}
	if len(admins) > 0 {
		if err := store.ReplaceGroupAdmins(context.Background(), e.db, g.ID, admins); err != nil {
			t.Fatal(err)
		}
	}
	return g
}

func (e *env) allow(t *testing.T, chatID int64) {
	t.Helper()
	if err := store.CreateAllowlistEntry(context.Background(), e.db, &store.GroupAllowlistEntry{ChatID: chatID, Source: store.AllowlistSourceManual, CreatedBy: rootID, CreatedAt: tNow}); err != nil {
		t.Fatal(err)
	}
}

func (e *env) setMode(t *testing.T, mode string) {
	t.Helper()
	err := e.db.Transaction(func(tx *gorm.DB) error {
		return store.SetAccessMode(context.Background(), tx, mode, rootID, tNow)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func ownerOf(id int64) store.GroupAdmin {
	return store.GroupAdmin{TelegramID: id, AdminType: store.AdminTypeOwner, DisplayName: "O"}
}

func adminOf(id int64) store.GroupAdmin {
	return store.GroupAdmin{TelegramID: id, AdminType: store.AdminTypeAdmin, DisplayName: "A"}
}

func idOf(g *store.Group) string { return strconv.FormatInt(g.ID, 10) }

func TestTable(t *testing.T) {
	want := map[string]authz.Entry{
		"group.view":                     {Types: []string{"owner", "admin"}},
		"group.info.refresh":             {Types: []string{"owner"}},
		"group.llm_upstreams.view":       {Types: []string{"owner", "admin"}},
		"group.llm_upstreams.manage":     {Types: []string{"owner"}, AdminSwitch: "llm_upstream_delegation"},
		"group.llm_upstreams.delegate":   {Types: []string{"owner"}},
		"instance.groups.list":           {},
		"instance.access.manage":         {},
		"instance.llm_upstreams.manage":  {},
		"group.blueprints.view":          {Types: []string{"owner", "admin"}},
		"group.blueprints.manage":        {Types: []string{"owner", "admin"}},
		"group.records.view":             {Types: []string{"owner", "admin"}},
		"group.records.delete":           {Types: []string{"owner", "admin"}},
		"group.retention.manage":         {Types: []string{"owner"}},
		"group.blueprints.gc":            {Types: []string{"owner"}},
		"instance.blueprints.manage":     {},
		"instance.profiles.manage":       {},
		"group.actions.view":             {Types: []string{"owner", "admin"}},
		"group.settings.manage":          {Types: []string{"owner", "admin"}},
		"group.records.export":           {Types: []string{"owner"}, AdminSwitch: "record_export_delegation"},
		"group.records.export.delegate":  {Types: []string{"owner"}},
		"instance.record_exports.manage": {},
		"group.kv.view":                  {Types: []string{"owner", "admin"}},
		"group.kv.manage":                {Types: []string{"owner", "admin"}},
		"group.service_bot.manage":       {Types: []string{"owner"}, AdminSwitch: "service_bot_delegation"},
		"group.service_bot.delegate":     {Types: []string{"owner"}},
		"group.send_nodes.manage":        {Types: []string{"owner"}, AdminSwitch: "send_nodes_delegation"},
		"group.send_nodes.enable":        {Types: []string{"owner"}},
		"instance.bots.manage":           {},
	}
	if !reflect.DeepEqual(authz.Table, want) {
		t.Fatalf("Table = %v", authz.Table)
	}
	if authz.ActionGroupView != "group.view" || authz.ActionGroupInfoRefresh != "group.info.refresh" ||
		authz.ActionGroupLLMUpstreamsView != "group.llm_upstreams.view" || authz.ActionGroupLLMUpstreamsManage != "group.llm_upstreams.manage" ||
		authz.ActionGroupLLMUpstreamsDelegate != "group.llm_upstreams.delegate" ||
		authz.ActionInstanceGroups != "instance.groups.list" || authz.ActionInstanceAccessMgr != "instance.access.manage" ||
		authz.ActionInstanceLLMUpstreams != "instance.llm_upstreams.manage" ||
		authz.ActionGroupBlueprintsView != "group.blueprints.view" || authz.ActionGroupBlueprintsManage != "group.blueprints.manage" ||
		authz.ActionGroupRecordsView != "group.records.view" ||
		authz.ActionGroupRecordsDelete != "group.records.delete" || authz.ActionGroupRetentionManage != "group.retention.manage" ||
		authz.ActionGroupBlueprintsGC != "group.blueprints.gc" ||
		authz.ActionInstanceBlueprints != "instance.blueprints.manage" || authz.ActionInstanceProfiles != "instance.profiles.manage" ||
		authz.ActionGroupActionsView != "group.actions.view" || authz.ActionGroupSettingsManage != "group.settings.manage" ||
		authz.ActionGroupRecordsExport != "group.records.export" || authz.ActionGroupRecordsExportDelegate != "group.records.export.delegate" ||
		authz.ActionInstanceRecordExports != "instance.record_exports.manage" || authz.SwitchRecordExportDelegation != "record_export_delegation" ||
		authz.ActionGroupKVView != "group.kv.view" || authz.ActionGroupKVManage != "group.kv.manage" {
		t.Fatal("action names changed")
	}
}

func TestAllowedActions(t *testing.T) {
	off := &store.Group{}
	on := &store.Group{LLMUpstreamDelegation: true}
	exp := &store.Group{RecordExportDelegation: true}
	sb := &store.Group{ServiceBotDelegation: true}
	sn := &store.Group{SendNodesDelegation: true}
	all := []string{"group.view", "group.info.refresh", "group.llm_upstreams.view", "group.llm_upstreams.manage", "group.llm_upstreams.delegate",
		"group.blueprints.view", "group.blueprints.manage", "group.records.view", "group.records.delete", "group.retention.manage", "group.blueprints.gc", "group.actions.view", "group.settings.manage",
		"group.records.export", "group.records.export.delegate", "group.kv.view", "group.kv.manage",
		"group.service_bot.manage", "group.service_bot.delegate", "group.send_nodes.manage", "group.send_nodes.enable"}
	adm := []string{"group.view", "group.llm_upstreams.view", "group.blueprints.view", "group.blueprints.manage", "group.records.view", "group.records.delete", "group.actions.view", "group.settings.manage", "group.kv.view", "group.kv.manage"}
	admOn := []string{"group.view", "group.llm_upstreams.view", "group.llm_upstreams.manage", "group.blueprints.view", "group.blueprints.manage", "group.records.view", "group.records.delete", "group.actions.view", "group.settings.manage", "group.kv.view", "group.kv.manage"}
	admExp := []string{"group.view", "group.llm_upstreams.view", "group.blueprints.view", "group.blueprints.manage", "group.records.view", "group.records.delete", "group.actions.view", "group.settings.manage", "group.records.export", "group.kv.view", "group.kv.manage"}
	admSB := append(append([]string{}, adm...), "group.service_bot.manage")
	admSN := append(append([]string{}, adm...), "group.send_nodes.manage")
	cases := []struct {
		c    authz.Caller
		typ  string
		g    *store.Group
		want []string
	}{
		{authz.Caller{IsRoot: true}, "", off, all},
		{authz.Caller{}, store.AdminTypeOwner, off, all},
		{authz.Caller{}, store.AdminTypeAdmin, off, adm},
		{authz.Caller{}, store.AdminTypeAdmin, on, admOn},
		{authz.Caller{}, store.AdminTypeAdmin, exp, admExp},
		{authz.Caller{}, store.AdminTypeAdmin, sb, admSB},
		{authz.Caller{}, store.AdminTypeAdmin, sn, admSN},
		{authz.Caller{}, store.AdminTypeAdmin, nil, adm},
		{authz.Caller{}, "", on, []string{}},
		{authz.Caller{}, "", exp, []string{}},
		{authz.Caller{}, "", sb, []string{}},
		{authz.Caller{}, "", sn, []string{}},
	}
	for _, c := range cases {
		if got := authz.AllowedActions(c.c, c.typ, c.g); !reflect.DeepEqual(got, c.want) {
			t.Fatalf("AllowedActions(%+v, %q, %+v) = %v", c.c, c.typ, c.g, got)
		}
	}
}

func TestAuthorizeLLMUpstreamDelegation(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	own := authz.Caller{TelegramID: ownerA}
	adm := authz.Caller{TelegramID: adminB}
	g := e.seed(t, -1, store.BotStatusPresent, time.Minute, ownerOf(ownerA), adminOf(adminB))
	actions := []string{authz.ActionGroupLLMUpstreamsView, authz.ActionGroupLLMUpstreamsManage, authz.ActionGroupLLMUpstreamsDelegate}

	check := func(t *testing.T, delegation bool, wantAdmin map[string]error) {
		t.Helper()
		if err := e.db.Model(&store.Group{}).Where("id = ?", g.ID).Update("llm_upstream_delegation", delegation).Error; err != nil {
			t.Fatal(err)
		}
		for _, a := range actions {
			if _, err := e.authz.Authorize(ctx, own, a, idOf(g)); err != nil {
				t.Fatalf("owner %s: %v", a, err)
			}
			grant, err := e.authz.Authorize(ctx, adm, a, idOf(g))
			if !errors.Is(err, wantAdmin[a]) {
				t.Fatalf("admin %s (delegation=%v): err = %v, want %v", a, delegation, err, wantAdmin[a])
			}
			cur := &store.Group{LLMUpstreamDelegation: delegation}
			if err == nil {
				cur = grant.Group
			}
			if listed := slices.Contains(authz.AllowedActions(adm, store.AdminTypeAdmin, cur), a); listed != (err == nil) {
				t.Fatalf("admin %s (delegation=%v): AllowedActions lists=%v, Authorize err=%v", a, delegation, listed, err)
			}
		}
	}
	t.Run("off", func(t *testing.T) {
		check(t, false, map[string]error{
			authz.ActionGroupLLMUpstreamsView:     nil,
			authz.ActionGroupLLMUpstreamsManage:   authz.ErrForbidden,
			authz.ActionGroupLLMUpstreamsDelegate: authz.ErrForbidden,
		})
	})
	t.Run("on", func(t *testing.T) {
		check(t, true, map[string]error{
			authz.ActionGroupLLMUpstreamsView:     nil,
			authz.ActionGroupLLMUpstreamsManage:   nil,
			authz.ActionGroupLLMUpstreamsDelegate: authz.ErrForbidden,
		})
	})
}

func TestAuthorize(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	root := authz.Caller{TelegramID: rootID, IsRoot: true}
	own := authz.Caller{TelegramID: ownerA}
	adm := authz.Caller{TelegramID: adminB}

	fresh := e.seed(t, -1, store.BotStatusPresent, time.Minute, ownerOf(ownerA), adminOf(adminB))
	left := e.seed(t, -2, store.BotStatusLeft, time.Minute, ownerOf(ownerA))
	dead := e.seed(t, -3, store.BotStatusPresent, 4*refresh, ownerOf(ownerA))
	e.tg.set(-3, errNetwork)
	gone := e.seed(t, -4, store.BotStatusPresent, 2*refresh, ownerOf(ownerA))
	e.tg.set(-4, errForbidden)
	usable := e.seed(t, -5, store.BotStatusPresent, 2*refresh, ownerOf(ownerA))
	e.tg.set(-5, errNetwork)

	t.Run("root", func(t *testing.T) {
		g, err := e.authz.Authorize(ctx, root, authz.ActionGroupInfoRefresh, idOf(left))
		if err != nil || g.Group == nil || g.Group.ID != left.ID || g.AdminType != "" {
			t.Fatalf("%+v %v", g, err)
		}
		if _, err := e.authz.Authorize(ctx, root, authz.ActionGroupView, idOf(dead)); err != nil || e.tg.count(-3) != 0 {
			t.Fatalf("root must not consult the admin list: %v", err)
		}
		if g, err := e.authz.Authorize(ctx, authz.Caller{TelegramID: ownerA, IsRoot: true}, authz.ActionGroupView, idOf(fresh)); err != nil || g.AdminType != store.AdminTypeOwner {
			t.Fatalf("root who is owner: %+v %v", g, err)
		}
		if _, err := e.authz.Authorize(ctx, root, authz.ActionInstanceAccessMgr, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := e.authz.Authorize(ctx, root, authz.ActionGroupView, "424242"); !errors.Is(err, authz.ErrNotFound) {
			t.Fatalf("missing group for root: %v", err)
		}
	})

	cases := []struct {
		name   string
		c      authz.Caller
		action string
		group  string
		want   error
	}{
		{"instance action", own, authz.ActionInstanceGroups, "", authz.ErrNotFound},
		{"instance action with group", own, authz.ActionInstanceAccessMgr, idOf(fresh), authz.ErrNotFound},
		{"unknown action", own, "group.nope", idOf(fresh), authz.ErrNotFound},
		{"unregistered group", own, authz.ActionGroupView, "424242", authz.ErrNotFound},
		{"bad group id", own, authz.ActionGroupView, "x", authz.ErrNotFound},
		{"bot left", own, authz.ActionGroupView, idOf(left), authz.ErrNotFound},
		{"list unavailable", own, authz.ActionGroupView, idOf(dead), authz.ErrUnknown},
		{"bot gone on sync", own, authz.ActionGroupView, idOf(gone), authz.ErrNotFound},
		{"not in list", authz.Caller{TelegramID: 77}, authz.ActionGroupView, idOf(fresh), authz.ErrNotFound},
		{"type too low", adm, authz.ActionGroupInfoRefresh, idOf(fresh), authz.ErrForbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := e.authz.Authorize(ctx, c.c, c.action, c.group); !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
		})
	}

	t.Run("allowed", func(t *testing.T) {
		g, err := e.authz.Authorize(ctx, adm, authz.ActionGroupView, idOf(fresh))
		if err != nil || g.Group.ID != fresh.ID || g.AdminType != store.AdminTypeAdmin || g.Stale || !g.SyncedAt.Equal(*fresh.AdminsSyncedAt) {
			t.Fatalf("%+v %v", g, err)
		}
		g, err = e.authz.Authorize(ctx, own, authz.ActionGroupInfoRefresh, idOf(usable))
		if err != nil || !g.Stale || g.AdminType != store.AdminTypeOwner {
			t.Fatalf("stale but usable: %+v %v", g, err)
		}
	})
}

func TestRootOnly(t *testing.T) {
	var r authz.RootOnly
	if _, err := r.Authorize(context.Background(), authz.Caller{IsRoot: true}, authz.ActionGroupView, "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Authorize(context.Background(), authz.Caller{}, authz.ActionGroupView, "1"); !errors.Is(err, authz.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestAuthorizeRefreshDuringCooldown(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	g := e.seed(t, -7, store.BotStatusPresent, 4*refresh, ownerOf(ownerA), adminOf(adminB))
	e.tg.set(-7, errNetwork)
	own := authz.Caller{TelegramID: ownerA}

	if _, err := e.authz.Authorize(ctx, own, authz.ActionGroupInfoRefresh, idOf(g)); !errors.Is(err, authz.ErrUnknown) {
		t.Fatalf("no cooldown, unusable list: %v", err)
	}
	if _, _, err := e.kv.TakeCooldown(ctx, kv.GroupManualKey(g.ID), time.Minute); err != nil {
		t.Fatal(err)
	}
	n := e.tg.count(-7)
	gr, err := e.authz.Authorize(ctx, own, authz.ActionGroupInfoRefresh, idOf(g))
	if err != nil || gr.AdminType != store.AdminTypeOwner || !gr.Stale || e.tg.count(-7) != n {
		t.Fatalf("cooldown: %+v %v, calls %d → %d", gr, err, n, e.tg.count(-7))
	}
	if _, err := e.authz.Authorize(ctx, authz.Caller{TelegramID: adminB}, authz.ActionGroupInfoRefresh, idOf(g)); !errors.Is(err, authz.ErrForbidden) {
		t.Fatalf("群管理员 during cooldown: %v", err)
	}
	if _, err := e.authz.Authorize(ctx, authz.Caller{TelegramID: 77}, authz.ActionGroupInfoRefresh, idOf(g)); !errors.Is(err, authz.ErrNotFound) {
		t.Fatalf("outsider during cooldown: %v", err)
	}
	if _, err := e.authz.Authorize(ctx, own, authz.ActionGroupView, idOf(g)); !errors.Is(err, authz.ErrUnknown) {
		t.Fatalf("group.view is not covered by the cooldown: %v", err)
	}
}
