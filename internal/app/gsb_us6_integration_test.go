//go:build integration

package app_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/store"
)

type gsbServiceBotJSON struct {
	Current *struct {
		Kind  string `json:"kind"`
		BotID *int64 `json:"bot_id"`
	} `json:"current"`
	Implicit         bool    `json:"implicit"`
	Serving          bool    `json:"serving"`
	NotServingReason *string `json:"not_serving_reason"`
	UnboundReason    *string `json:"unbound_reason"`
	MainBot          struct {
		Status string `json:"status"`
	} `json:"main_bot"`
	Candidates []struct {
		Kind       string  `json:"kind"`
		BotID      *int64  `json:"bot_id"`
		Selectable bool    `json:"selectable"`
		Why        *string `json:"why"`
	} `json:"candidates"`
}

type gsbGroupJSON struct {
	Serving          bool    `json:"serving"`
	NotServingReason *string `json:"not_serving_reason"`
	ServiceBot       struct {
		Kind       *string `json:"kind"`
		Implicit   bool    `json:"implicit"`
		Delegation bool    `json:"delegation"`
	} `json:"service_bot"`
}

type gsbGrantJSON struct {
	Exception *bool `json:"exception"`
	Default   bool  `json:"default"`
	Effective bool  `json:"effective"`
}

func gsbUnchosen(t *testing.T, e *plEnv, gid int64) {
	t.Helper()
	if err := e.DB.Table("groups").Where("id = ?", gid).
		UpdateColumns(map[string]any{"service_bot_kind": "", "service_bot_id": nil, "instance_bot_grant": nil}).Error; err != nil {
		t.Fatal(err)
	}
}

func gsbServiceBot(t *testing.T, e *plEnv, c *http.Client, gid int64) gsbServiceBotJSON {
	t.Helper()
	r := e.call(t, c, http.MethodGet, "/api/groups/"+gcIDs(gid)+"/service-bot", nil)
	r.want(t, "getGroupServiceBot", http.StatusOK)
	var out gsbServiceBotJSON
	mustJSON(t, r.body, &out)
	return out
}

func gsbSelectInstance(t *testing.T, e *plEnv, c *http.Client, gid int64) gcResp {
	t.Helper()
	return e.call(t, c, http.MethodPut, "/api/groups/"+gcIDs(gid)+"/service-bot", map[string]any{"kind": "instance", "bot_id": nil})
}

func gsbClear(t *testing.T, e *plEnv, c *http.Client, gid int64) gcResp {
	t.Helper()
	return e.call(t, c, http.MethodDelete, "/api/groups/"+gcIDs(gid)+"/service-bot", nil)
}

func gsbSetGrant(t *testing.T, e *plEnv, gid int64, exception *bool) gsbGrantJSON {
	t.Helper()
	r := e.call(t, e.root, http.MethodPut, "/api/root/groups/"+gcIDs(gid)+"/instance-bot-grant", map[string]any{"exception": exception})
	r.want(t, "setInstanceBotGrant", http.StatusOK)
	var out gsbGrantJSON
	mustJSON(t, r.body, &out)
	return out
}

func gsbGroup(t *testing.T, e *plEnv, c *http.Client, gid int64) gsbGroupJSON {
	t.Helper()
	r := e.call(t, c, http.MethodGet, "/api/groups/"+gcIDs(gid), nil)
	r.want(t, "getGroup", http.StatusOK)
	var out gsbGroupJSON
	mustJSON(t, r.body, &out)
	return out
}

func gsbServingAgrees(t *testing.T, e *plEnv, gid, chat int64, want bool, reason string) {
	t.Helper()
	g := gsbGroup(t, e, e.owner, gid)
	gotReason := ""
	if g.NotServingReason != nil {
		gotReason = *g.NotServingReason
	}
	if g.Serving != want || gotReason != reason {
		t.Fatalf("getGroup: serving %v reason %q, want %v %q", g.Serving, gotReason, want, reason)
	}
	if mg := findMyGroup(myGroups(t, e.AppEnv, e.owner), gid); mg == nil || mg.Serving != want {
		t.Fatalf("listMyGroups item = %+v, want serving %v", mg, want)
	}
	if it := findRootGroup(listAllGroups(t, e.AppEnv, e.root, nil), chat); it == nil || it.Serving != want {
		t.Fatalf("listAllGroups item = %+v, want serving %v", it, want)
	}
}

func gsbStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func TestGSBUS6OpenModeInstanceBotNeedsGrant(t *testing.T) {
	const chat = int64(-1006601)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	gsbUnchosen(t, e, e.gid)
	e.only(t, plGraph(plSource(false, false, false), plRecord("")))

	sb := gsbServiceBot(t, e, e.owner, e.gid)
	if sb.Current != nil || sb.Implicit || sb.Serving || gsbStr(sb.NotServingReason) != "none_selected" || sb.MainBot.Status != store.BotStatusPresent {
		t.Fatalf("never chosen: %+v", sb)
	}
	if len(sb.Candidates) == 0 || sb.Candidates[0].Kind != "instance" || sb.Candidates[0].Selectable || gsbStr(sb.Candidates[0].Why) != "instance_not_granted" {
		t.Fatalf("instance candidate: %+v", sb.Candidates)
	}
	gsbSelectInstance(t, e, e.owner, e.gid).wantReason(t, "setGroupServiceBot without grant", http.StatusConflict, "instance_not_granted")
	gsbServingAgrees(t, e, e.gid, chat, false, "none_selected")

	e.push(models.Message{ID: 66001, Text: "before"})
	gsbSettle(t, e.AppEnv)
	if rs := gsbRecords(t, e.AppEnv, chat); len(rs) != 0 {
		t.Fatalf("records before the grant: %d", len(rs))
	}

	yes := true
	if g := gsbSetGrant(t, e, e.gid, &yes); g.Exception == nil || !*g.Exception || g.Default || !g.Effective {
		t.Fatalf("grant = %+v", g)
	}
	sb = gsbServiceBot(t, e, e.owner, e.gid)
	if !sb.Candidates[0].Selectable || sb.Candidates[0].Why != nil {
		t.Fatalf("granted instance candidate: %+v", sb.Candidates[0])
	}
	r := gsbSelectInstance(t, e, e.owner, e.gid)
	r.want(t, "setGroupServiceBot", http.StatusOK)
	sb = gsbServiceBotJSON{}
	mustJSON(t, r.body, &sb)
	if sb.Current == nil || sb.Current.Kind != "instance" || sb.Implicit || !sb.Serving || sb.NotServingReason != nil {
		t.Fatalf("after select: %+v", sb)
	}
	gsbServingAgrees(t, e, e.gid, chat, true, "")

	e.push(models.Message{ID: 66002, Text: "after"})
	e.WaitRecords(t, e.gid, 1, waitTimeout)

	if g := gsbSetGrant(t, e, e.gid, nil); g.Exception != nil || g.Effective {
		t.Fatalf("grant reset = %+v", g)
	}
	gsbServingAgrees(t, e, e.gid, chat, false, "instance_not_granted")
}

func TestGSBUS6DelegationLetsAdminsChange(t *testing.T) {
	const chat = int64(-1006602)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	gsbUnchosen(t, e, e.gid)
	yes := true
	gsbSetGrant(t, e, e.gid, &yes)

	gsbSelectInstance(t, e, e.admin, e.gid).want(t, "admin setGroupServiceBot", http.StatusForbidden)
	gsbClear(t, e, e.admin, e.gid).want(t, "admin clearGroupServiceBot", http.StatusForbidden)
	if g := dbGroup(t, e.AppEnv, chat); g.ServiceBotKind != "" || g.ServiceBotEpoch != 0 {
		t.Fatalf("refused calls changed the group: %+v", g)
	}

	r := e.call(t, e.owner, http.MethodPut, "/api/groups/"+gcIDs(e.gid)+"/service-bot-delegation", map[string]any{"enabled": true})
	r.want(t, "setServiceBotDelegation", http.StatusOK)
	if g := gsbGroup(t, e, e.owner, e.gid); !g.ServiceBot.Delegation {
		t.Fatalf("delegation not shown: %+v", g.ServiceBot)
	}

	gsbSelectInstance(t, e, e.admin, e.gid).want(t, "admin setGroupServiceBot with delegation", http.StatusOK)
	gsbClear(t, e, e.admin, e.gid).want(t, "admin clearGroupServiceBot with delegation", http.StatusOK)
	if g := dbGroup(t, e.AppEnv, chat); g.ServiceBotKind != "none" || g.UnboundReason == nil || *g.UnboundReason != "manual" {
		t.Fatalf("after admin clear: %+v", g)
	}
}

func TestGSBUS6AllowlistNeverChosenUsesInstanceBot(t *testing.T) {
	const chat = int64(-1006603)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	gsbUnchosen(t, e, e.gid)
	e.only(t, plGraph(plSource(false, false, false), plRecord("")))
	rootAPI{env: e.AppEnv, c: e.root}.setMode(t, store.AccessModeAllowlist)

	sb := gsbServiceBot(t, e, e.owner, e.gid)
	if sb.Current == nil || sb.Current.Kind != "instance" || !sb.Implicit || !sb.Serving {
		t.Fatalf("allowlisted, never chosen: %+v", sb)
	}
	if g := gsbGroup(t, e, e.owner, e.gid); g.ServiceBot.Kind == nil || *g.ServiceBot.Kind != "instance" || !g.ServiceBot.Implicit {
		t.Fatalf("group page service bot: %+v", g.ServiceBot)
	}
	gsbServingAgrees(t, e, e.gid, chat, true, "")
	e.push(models.Message{ID: 66101, Text: "implicit"})
	e.WaitRecords(t, e.gid, 1, waitTimeout)

	gsbSelectInstance(t, e, e.owner, e.gid).want(t, "setGroupServiceBot", http.StatusOK)
	r := gsbClear(t, e, e.owner, e.gid)
	r.want(t, "clearGroupServiceBot", http.StatusOK)
	sb = gsbServiceBotJSON{}
	mustJSON(t, r.body, &sb)
	if sb.Current != nil || sb.Implicit || sb.Serving || gsbStr(sb.NotServingReason) != "unbound" || gsbStr(sb.UnboundReason) != "manual" {
		t.Fatalf("after unbind: %+v", sb)
	}
	gsbServingAgrees(t, e, e.gid, chat, false, "unbound")

	e.push(models.Message{ID: 66102, Text: "unbound"})
	gsbSettle(t, e.AppEnv)
	if rs := gsbRecords(t, e.AppEnv, chat); len(rs) != 1 {
		t.Fatalf("records after unbind: %d, want 1", len(rs))
	}
	stayQuiet(t, e.AppEnv, "leaveChat", chat, 0)

	gsbSelectInstance(t, e, e.owner, e.gid).want(t, "setGroupServiceBot again", http.StatusOK)
	gsbServingAgrees(t, e, e.gid, chat, true, "")
}

func TestGSBUS6RemovedFromAllowlistMainBotLeaves(t *testing.T) {
	const chat = int64(-1006604)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	gsbUnchosen(t, e, e.gid)
	rootAPI{env: e.AppEnv, c: e.root}.setMode(t, store.AccessModeAllowlist)
	gsbServingAgrees(t, e, e.gid, chat, true, "")

	r := e.call(t, e.root, http.MethodDelete, "/api/root/allowlist/"+chatPath(chat), nil)
	if r.code != http.StatusOK && r.code != http.StatusNoContent {
		t.Fatalf("deleteAllowlistEntry: %d %s", r.code, r.body)
	}
	waitChatCalls(t, e.AppEnv, "leaveChat", chat, 1)
	waitBotStatus(t, e.AppEnv, chat, store.BotStatusLeft)
}

func TestGSBUS6PreviewMatchesSwitch(t *testing.T) {
	const chat = int64(-1006605)
	const denied, chosen, gone = int64(-1006606), int64(-1006607), int64(-1006608)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	gsbUnchosen(t, e, e.gid)
	ids := map[int64]int64{chat: e.gid}
	for _, c := range []int64{denied, chosen, gone} {
		ids[c] = gsbJoin(t, e.AppEnv, c, groupOwnerID, groupAdminID).ID
		gsbUnchosen(t, e, ids[c])
	}
	no, yes := false, true
	gsbSetGrant(t, e, ids[denied], &no)
	gsbSetGrant(t, e, ids[chosen], &yes)
	gsbSelectInstance(t, e, e.owner, ids[chosen]).want(t, "setGroupServiceBot", http.StatusOK)
	e.TG.KickBot(gone, groupOwnerID)
	waitBotStatus(t, e.AppEnv, gone, store.BotStatusLeft)

	servingSet := func() map[int64]bool {
		out := map[int64]bool{}
		for _, it := range listAllGroups(t, e.AppEnv, e.root, url.Values{"serving": {"true"}}) {
			out[it.ChatID] = true
		}
		return out
	}
	before := servingSet()

	r := e.call(t, e.root, http.MethodGet, "/api/root/access-mode/preview?mode=allowlist", nil)
	r.want(t, "previewAccessMode", http.StatusOK)
	var preview struct {
		Added             int `json:"added_to_allowlist"`
		InstanceBotGroups int `json:"instance_bot_groups"`
	}
	mustJSON(t, r.body, &preview)

	rootAPI{env: e.AppEnv, c: e.root}.setMode(t, store.AccessModeAllowlist)
	after := servingSet()
	started := 0
	for c := range after {
		if !before[c] {
			started++
		}
	}
	if preview.InstanceBotGroups != 1 || started != preview.InstanceBotGroups || !after[chat] || after[denied] || !after[chosen] {
		t.Fatalf("preview %+v; serving before %v, after %v", preview, before, after)
	}

	e.only(t, plGraph(plSource(false, false, false), plRecord("")))
	e.push(models.Message{ID: 66201, Text: "main bot now"})
	e.WaitRecords(t, e.gid, 1, waitTimeout)
}

func TestGSBUS6MainBotStaysWhenNotServing(t *testing.T) {
	const chat = int64(-1006609)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	gsbUnchosen(t, e, e.gid)
	e.only(t, plGraph(plSource(false, false, false), plRecord("")))
	gsbServingAgrees(t, e, e.gid, chat, false, "none_selected")

	e.push(models.Message{ID: 66301, Text: "hello"})
	e.TG.Rename(chat, "renamed while not serving")
	eventually(t, "title refreshed", func() bool { return dbGroup(t, e.AppEnv, chat).Title == "renamed while not serving" })
	e.TG.SetBotAdmin(chat, true)
	e.TG.SetMemberStatus(chat, groupAdminID, models.ChatMemberTypeMember)
	eventually(t, "admin list refreshed", func() bool {
		_, err := store.GetGroupAdmin(context.Background(), e.DB, e.gid, groupAdminID)
		return err != nil
	})
	gsbSettle(t, e.AppEnv)
	stayQuiet(t, e.AppEnv, "leaveChat", chat, 0)
	if g := dbGroup(t, e.AppEnv, chat); g.BotStatus != store.BotStatusPresent {
		t.Fatalf("bot status = %s", g.BotStatus)
	}
	if rs := gsbRecords(t, e.AppEnv, chat); len(rs) != 0 {
		t.Fatalf("records while not serving: %d", len(rs))
	}
}

func TestGSBUS6AllowlistUnboundUserBotNoFallback(t *testing.T) {
	const chat, x = int64(-1003902), int64(7911)
	e, ub := gsbPipeline(t, chat, nil)
	gsbUnchosen(t, e, e.gid)
	rootAPI{env: e.AppEnv, c: e.root}.setMode(t, store.AccessModeAllowlist)
	if sb := gsbServiceBot(t, e, e.owner, e.gid); !sb.Implicit || !sb.Serving {
		t.Fatalf("allowlisted, never chosen: %+v", sb)
	}
	gsbServe(t, e, ub, groupOwnerID, x)
	e.only(t, plGraph(plSource(false, false, false), plRecord("")))

	ub.setGrant(t, e.owner, x, e.gid, false).want(t, "grant off", http.StatusNoContent)
	sb := gsbServiceBot(t, e, e.owner, e.gid)
	if sb.Current != nil || sb.Implicit || sb.Serving || gsbStr(sb.NotServingReason) != "unbound" {
		t.Fatalf("after unbind: %+v", sb)
	}
	e.push(models.Message{ID: 39001, Text: "x"})
	e.WaitIdle(t)
	if rs := gsbRecords(t, e.AppEnv, chat); len(rs) != 0 {
		t.Fatalf("instance bot took over: %d records", len(rs))
	}
}
