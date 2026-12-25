//go:build integration

package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/config"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

type m8bRootRow struct {
	ID       int64      `json:"id"`
	ChatID   int64      `json:"chat_id"`
	LeftAt   *time.Time `json:"left_at"`
	PurgeAt  *time.Time `json:"purge_at"`
	PurgedAt *time.Time `json:"purged_at"`
	raw      map[string]json.RawMessage
}

func (e *m8bEnv) rootRow(t *testing.T, gid int64) *m8bRootRow {
	t.Helper()
	r := e.call(t, e.root, http.MethodGet, "/api/root/groups?limit=100", nil)
	r.want(t, "listAllGroups", http.StatusOK)
	var page struct {
		Items []json.RawMessage `json:"items"`
	}
	mustJSON(t, r.body, &page)
	for _, raw := range page.Items {
		var row m8bRootRow
		mustJSON(t, raw, &row)
		if row.ID == gid {
			mustJSON(t, raw, &row.raw)
			return &row
		}
	}
	return nil
}

func m8bAfterLeft(d time.Duration) func(*testutil.AppOptions) {
	return func(o *testutil.AppOptions) {
		prev := o.Configure
		o.Configure = func(c *config.Config) {
			if prev != nil {
				prev(c)
			}
			c.Groups.RetentionAfterLeft = d
		}
	}
}

func (e *m8bEnv) kick(t *testing.T, chat, gid int64, ago time.Duration) {
	t.Helper()
	e.TG.KickBot(chat, groupOwnerID)
	waitBotStatus(t, e.AppEnv, chat, store.BotStatusLeft)
	at := e.clk.Now().Add(-ago)
	e.leftAt(t, gid, &at)
}

func (e *m8bEnv) rejoin(t *testing.T, chat, gid int64) {
	t.Helper()
	e.TG.AddBot(chat, groupOwnerID)
	waitBotStatus(t, e.AppEnv, chat, store.BotStatusPresent)
	eventually(t, "owner sees group again", func() bool {
		return e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(gid), nil).code == http.StatusOK
	})
}

type m8bFull struct {
	gid, chat, bp int64
	recs          []int64
	allowlisted   bool
}

func (e *m8bEnv) fill(t *testing.T, chat, gid int64) m8bFull {
	t.Helper()
	ctx := context.Background()
	f := m8bFull{gid: gid, chat: chat}
	var vid int64
	f.bp, vid = e.blueprintIn(t, gid, "full")
	f.recs = e.records(t, gid, f.bp, vid, 3, time.Now().UTC(), "lbl")
	e.logs(t, gid, 2, time.Now().UTC())
	if err := kv.NewStore(e.Valkey).PutTrace(ctx, f.bp, "m8us8-"+gcIDs(f.bp), []byte("{}"), time.Now(), time.Hour, 50); err != nil {
		t.Fatal(err)
	}
	e.call(t, e.owner, http.MethodPost, gcPath(gid), map[string]any{"template_id": e.tpl, "name": "own", "key": gcKey1}).want(t, "createGroupLLMUpstream", http.StatusCreated)
	e.call(t, e.owner, http.MethodPut, "/api/groups/"+gcIDs(gid)+"/settings", map[string]any{"delete_service_messages": []string{"join"}, "mute_channel_as_ban": true}).want(t, "setGroupSettings", http.StatusOK)
	e.setOwn(t, e.owner, gid, m8bP(200), m8bP(30)).want(t, "setGroupRetention", http.StatusOK)
	e.call(t, e.root, http.MethodPut, "/api/root/groups/"+gcIDs(gid)+"/limits", map[string]any{"blueprint_limit": 7, "llm_upstream_limit": nil}).want(t, "setGroupLimits", http.StatusOK)
	e.setCap(t, gid, m8bP(500), nil)
	e.m7GroupQuota(t, e.jev, gid, "calls", "month", 99)
	e.tx(t, func(tx *gorm.DB) error {
		if err := tx.Model(&store.Group{}).Where("id = ?", gid).Update("grant_references", true).Error; err != nil {
			return err
		}
		if err := tx.Create(&store.AdmissionRequest{ChatID: chat, Title: "x", FirstSeenAt: time.Now(), LastSeenAt: time.Now(), Count: 1, Status: store.AdmissionRejected}).Error; err != nil {
			return err
		}
		return tx.Create(&store.GroupAllowlistEntry{ChatID: chat, Source: "manual", CreatedBy: rootID, CreatedAt: time.Now()}).Error
	})
	e.usageAt(t, time.Now())
	return f
}

func TestMS8US8(t *testing.T) {
	e := m8bStart(t, -1008800, m8bAfterLeft(time.Hour))
	full := e.fill(t, -1008800, e.gid)
	stay := e.newGroup(t, -1008801)
	back := e.newGroup(t, -1008802)
	old := e.newGroup(t, -1008803)
	bBack, _ := e.blueprintIn(t, back, "back")
	bOld, _ := e.blueprintIn(t, old, "old")
	ancient := e.clk.Now().Add(-1000 * time.Hour)
	e.leftAt(t, old, &ancient)

	e.kick(t, full.chat, full.gid, 2*time.Hour)
	e.kick(t, -1008802, back, 30*time.Minute)

	t.Run("AS8 bot 不在群内时群管理员进不去，我的群里只置灰", func(t *testing.T) {
		var mine struct {
			Items []struct {
				ID        int64  `json:"id"`
				BotStatus string `json:"bot_status"`
			} `json:"items"`
		}
		mustJSON(t, e.call(t, e.admin, http.MethodGet, "/api/groups", nil).body, &mine)
		for _, g := range mine.Items {
			if g.ID == full.gid && g.BotStatus != store.BotStatusLeft {
				t.Fatalf("left group listed as %q", g.BotStatus)
			}
		}
		e.call(t, e.admin, http.MethodGet, "/api/groups/"+gcIDs(full.gid), nil).want(t, "getGroup while left", http.StatusNotFound)
		if e.rootRow(t, full.gid) == nil {
			t.Fatal("root list lacks the left group")
		}
	})

	t.Run("AS2 清之前有 purge_at", func(t *testing.T) {
		r := e.rootRow(t, full.gid)
		if r.PurgeAt == nil || r.LeftAt == nil || !r.PurgeAt.Equal(r.LeftAt.Add(time.Hour)) || r.PurgedAt != nil {
			t.Fatalf("row %+v", r)
		}
		s := e.rootRow(t, stay)
		if _, ok := s.raw["purge_at"]; ok {
			t.Fatalf("present group has purge_at: %s", s.raw["purge_at"])
		}
		if _, ok := s.raw["purged_at"]; ok {
			t.Fatal("present group has purged_at")
		}
	})

	e.rejoin(t, -1008802, back)
	e.sweep(t)

	t.Run("AS1 AS9 离群两小时：清掉内容，留下 Root 的设置", func(t *testing.T) {
		gid := full.gid
		for name, n := range map[string]int64{
			"folders":    e.count(t, &store.BlueprintFolder{}, "group_id = ?", gid),
			"blueprints": e.count(t, &store.Blueprint{}, "group_id = ?", gid),
			"versions":   e.count(t, &store.BlueprintVersion{}, "group_id = ?", gid),
			"records":    e.count(t, &store.ExecutionRecord{}, "group_id = ?", gid),
			"labels":     e.count(t, &store.ExecutionRecordLabel{}, "group_id = ?", gid),
			"refs":       e.count(t, &store.ImageRef{}, "group_id = ?", gid),
			"logs":       e.count(t, &store.ActionLog{}, "group_id = ?", gid),
			"upstreams":  e.count(t, &store.GroupLLMUpstream{}, "group_id = ?", gid),
			"admins":     e.count(t, &store.GroupAdmin{}, "group_id = ?", gid),
		} {
			if n != 0 {
				t.Errorf("%s left: %d", name, n)
			}
		}
		if n, _ := e.Valkey.Exists(context.Background(), kv.BlueprintTracesKey(full.bp), kv.TraceKey("m8us8-"+gcIDs(full.bp))).Result(); n != 0 {
			t.Errorf("valkey traces left: %d", n)
		}
		for name, n := range map[string]int64{
			"usage":     e.count(t, &store.UsageRecord{}, "group_id = ?", gid),
			"allowlist": e.count(t, &store.GroupAllowlistEntry{}, "chat_id = ?", full.chat),
			"requests":  e.count(t, &store.AdmissionRequest{}, "chat_id = ?", full.chat),
			"quota":     e.count(t, &store.LLMUpstreamGroupQuota{}, "group_id = ?", gid),
		} {
			if n == 0 {
				t.Errorf("%s gone", name)
			}
		}
		g := dbGroup(t, e.AppEnv, full.chat)
		if g == nil || g.PurgedAt == nil || g.DeleteServiceMessages != "[]" || g.MuteChannelAsBan || g.RetentionRecords != nil || g.RetentionDays != nil ||
			!m8bEq(g.BlueprintLimit, 7) || g.GrantReferences == nil || !*g.GrantReferences || !m8bEq(g.RetentionCapRecords, 500) {
			t.Fatalf("group row %+v", g)
		}
		e.waitLog(t, "group data purged", 1)
	})

	t.Run("AS2 清之后有 purged_at", func(t *testing.T) {
		r := e.rootRow(t, full.gid)
		if r.PurgedAt == nil || r.PurgeAt != nil {
			t.Fatalf("row %+v", r)
		}
	})

	t.Run("AS3 期限内回群：什么都没删，left_at 是 null", func(t *testing.T) {
		if e.count(t, &store.Blueprint{}, "id = ?", bBack) != 1 {
			t.Fatal("rejoined group purged")
		}
		var g struct {
			LeftAt *time.Time `json:"left_at"`
		}
		mustJSON(t, e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(back), nil).body, &g)
		if g.LeftAt != nil {
			t.Fatalf("left_at %v", g.LeftAt)
		}
	})

	t.Run("AS7 在群内、left_at 很久以前：不删", func(t *testing.T) {
		if e.count(t, &store.Blueprint{}, "id = ?", bOld) != 1 {
			t.Fatal("present group purged")
		}
	})

	t.Run("AS5 清完以后回群：只有一个空的默认蓝图组，Root 的例外还在", func(t *testing.T) {
		e.rejoin(t, full.chat, full.gid)
		r := e.call(t, e.owner, http.MethodGet, bpPath(full.gid), nil)
		r.want(t, "listBlueprints", http.StatusOK)
		var l fdLayoutJSON
		mustJSON(t, r.body, &l)
		if len(l.Folders) != 1 || !l.Folders[0].IsDefault || len(l.Folders[0].Blueprints) != 0 {
			t.Fatalf("layout %+v", l)
		}
		var lim lgLayoutJSON
		mustJSON(t, r.body, &lim)
		if lim.BlueprintLimit != 7 || !lim.BlueprintLimitCustom {
			t.Fatalf("limit %+v", lim)
		}
		if ret := e.groupRetention(t, e.owner, full.gid); !m8bEq(ret.Cap.Records, 500) || !ret.CapCustom || ret.Own.Records != nil {
			t.Fatalf("retention %+v", ret)
		}
	})
}

func TestMS8US8Off(t *testing.T) {
	e := m8bStart(t, -1008810, nil)
	bp, _ := e.blueprintIn(t, e.gid, "off")
	e.kick(t, -1008810, e.gid, 365*24*time.Hour)
	e.sweep(t)
	t.Run("AS6 retention_after_left 是 0：离群一年也不删", func(t *testing.T) {
		if e.count(t, &store.Blueprint{}, "id = ?", bp) != 1 || dbGroup(t, e.AppEnv, -1008810).PurgedAt != nil {
			t.Fatal("purged with after_left 0")
		}
		if r := e.rootRow(t, e.gid); r.PurgeAt != nil {
			t.Fatalf("purge_at %v", r.PurgeAt)
		}
	})
}
