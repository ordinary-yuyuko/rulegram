//go:build integration

package app_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/botmsg"
	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/groups"
	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

type rootRefJSON struct {
	TelegramID  int64   `json:"telegram_id"`
	DisplayName *string `json:"display_name"`
}

type allowlistJSON struct {
	ChatID    int64       `json:"chat_id"`
	Title     *string     `json:"title"`
	Source    string      `json:"source"`
	CreatedBy rootRefJSON `json:"created_by"`
	CreatedAt time.Time   `json:"created_at"`
	Group     *struct {
		ID        int64  `json:"id"`
		BotStatus string `json:"bot_status"`
	} `json:"group"`
}

type admissionJSON struct {
	ChatID      int64        `json:"chat_id"`
	Title       string       `json:"title"`
	AddedBy     *addedByJSON `json:"added_by"`
	FirstSeenAt time.Time    `json:"first_seen_at"`
	LastSeenAt  time.Time    `json:"last_seen_at"`
	Count       int          `json:"count"`
	Status      string       `json:"status"`
}

type rootAPI struct {
	env *testutil.AppEnv
	c   *http.Client
}

func (r rootAPI) url(path string) string { return r.env.BaseURL + path }

func (r rootAPI) setMode(t *testing.T, mode string) int {
	t.Helper()
	code, body := callJSON(t, r.c, http.MethodPut, r.url("/api/root/access-mode"), map[string]string{"mode": mode})
	wantStatus(t, "setAccessMode "+mode, code, body, http.StatusOK)
	var out struct {
		Mode  string `json:"mode"`
		Added int    `json:"added_to_allowlist"`
	}
	mustJSON(t, body, &out)
	if out.Mode != mode {
		t.Fatalf("setAccessMode returned mode %q", out.Mode)
	}
	return out.Added
}

func (r rootAPI) allowlist(t *testing.T) map[int64]allowlistJSON {
	t.Helper()
	out := map[int64]allowlistJSON{}
	q := url.Values{"limit": {"2"}}
	for range 100 {
		code, body := callJSON(t, r.c, http.MethodGet, r.url("/api/root/allowlist?"+q.Encode()), nil)
		wantStatus(t, "listAllowlist", code, body, http.StatusOK)
		var p struct {
			Items      []allowlistJSON `json:"items"`
			NextCursor *string         `json:"next_cursor"`
		}
		mustJSON(t, body, &p)
		for _, it := range p.Items {
			if _, dup := out[it.ChatID]; dup {
				t.Fatalf("allowlist entry %d on two pages", it.ChatID)
			}
			out[it.ChatID] = it
		}
		if p.NextCursor == nil {
			return out
		}
		q.Set("cursor", *p.NextCursor)
	}
	t.Fatal("listAllowlist: cursor never ended")
	return nil
}

func (r rootAPI) requests(t *testing.T, status string) map[int64]admissionJSON {
	t.Helper()
	out := map[int64]admissionJSON{}
	q := url.Values{"status": {status}, "limit": {"2"}}
	for range 100 {
		code, body := callJSON(t, r.c, http.MethodGet, r.url("/api/root/admission-requests?"+q.Encode()), nil)
		wantStatus(t, "listAdmissionRequests "+status, code, body, http.StatusOK)
		var p struct {
			Items      []admissionJSON `json:"items"`
			NextCursor *string         `json:"next_cursor"`
		}
		mustJSON(t, body, &p)
		for _, it := range p.Items {
			out[it.ChatID] = it
		}
		if p.NextCursor == nil {
			return out
		}
		q.Set("cursor", *p.NextCursor)
	}
	t.Fatal("listAdmissionRequests: cursor never ended")
	return nil
}

func (r rootAPI) post(t *testing.T, path string, body any) (int, []byte) {
	t.Helper()
	return callJSON(t, r.c, http.MethodPost, r.url(path), body)
}

func (r rootAPI) decide(t *testing.T, chatID int64, verb string) (int, []byte) {
	t.Helper()
	return r.post(t, "/api/root/admission-requests/"+chatPath(chatID)+"/"+verb, nil)
}

func (r rootAPI) remove(t *testing.T, chatID int64) {
	t.Helper()
	code, body := callJSON(t, r.c, http.MethodDelete, r.url("/api/root/allowlist/"+chatPath(chatID)), nil)
	wantStatus(t, "removeAllowlistEntry", code, body, http.StatusNoContent)
}

// waitLeave waits for the n-th leaveChat to chatID and returns the leave notices sent to it so far.
func waitLeave(t *testing.T, env *testutil.AppEnv, chatID int64, n int) int {
	t.Helper()
	leaves := waitChatCalls(t, env, "leaveChat", chatID, n)
	notices := chatCalls(env, "sendMessage", chatID)
	for _, m := range notices {
		if m.At.After(leaves[n-1].At) {
			t.Fatalf("chat %d: 退群提示 sent after leaveChat", chatID)
		}
	}
	return len(notices)
}

// pushUntil keeps sending group messages until chatID has n calls of method; a single message may
// land inside the probe cooldown and be dropped.
func pushUntil(t *testing.T, env *testutil.AppEnv, chatID, from int64, method string, n int) {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for time.Now().Before(deadline) {
		if len(chatCalls(env, method, chatID)) >= n {
			return
		}
		env.TG.PushGroupText(chatID, from, "ping")
		env.TG.WaitFor(method, len(env.TG.Calls(method))+1, 200*time.Millisecond)
	}
	t.Fatalf("chat %d never got %d %s calls", chatID, n, method)
}

func waitRequest(t *testing.T, r rootAPI, status string, chatID int64, cond func(admissionJSON) bool) admissionJSON {
	t.Helper()
	var got admissionJSON
	eventually(t, "Bot准入申请 state", func() bool {
		var ok bool
		got, ok = r.requests(t, status)[chatID]
		return ok && cond(got)
	})
	return got
}

func TestAdmission(t *testing.T) {
	const locale = "zh-CN"
	env := startGroupsApp(t, groupsAppOpts{Configure: func(c *config.Config) { c.Groups.DefaultLocale = locale }})
	r := rootAPI{env: env.AppEnv, c: browserFor(t, env.AppEnv, rootID)}
	notice := botmsg.Text(locale, botmsg.KindLeaveNotice, nil)
	const p1, p2 = int64(-1005001), int64(-1005002)
	const x, y, z = int64(-1005101), int64(-1005102), int64(-1005103)

	t.Run("切到白名单模式：bot 所在的群都加入 Bot加群白名单，不退群", func(t *testing.T) {
		for _, c := range []int64{p1, p2} {
			newGroupWithAdmins(env.AppEnv, c, "present "+chatPath(c), models.ChatTypeSupergroup, groupOwnerID)
			env.TG.AddBot(c, groupOwnerID)
			waitRegistered(t, env.AppEnv, c)
		}
		if added := r.setMode(t, store.AccessModeAllowlist); added != 2 {
			t.Fatalf("added_to_allowlist = %d, want 2", added)
		}
		al := r.allowlist(t)
		for _, c := range []int64{p1, p2} {
			if e, ok := al[c]; !ok || e.Source != store.AllowlistSourceModeSwitch || e.Group == nil || e.Group.BotStatus != store.BotStatusPresent {
				t.Fatalf("allowlist entry %d = %+v", c, e)
			}
			stayQuiet(t, env.AppEnv, "leaveChat", c, 0)
		}
		if added := r.setMode(t, store.AccessModeAllowlist); added != 0 {
			t.Fatalf("switching to the same mode added %d", added)
		}
	})

	t.Run("拉进非白名单群：退群提示后退群，记一条 Bot准入申请；再拉次数变 2", func(t *testing.T) {
		newGroupWithAdmins(env.AppEnv, x, "Blocked X", models.ChatTypeSupergroup, groupOwnerID)
		env.TG.AddBot(x, 21)
		if n := waitLeave(t, env.AppEnv, x, 1); n != 1 {
			t.Fatalf("退群提示 count = %d, want 1", n)
		}
		if got := chatCalls(env.AppEnv, "sendMessage", x)[0].Params["text"]; got != notice {
			t.Fatalf("退群提示 = %q, want the %s text %q", got, locale, notice)
		}
		req := waitRequest(t, r, store.AdmissionPending, x, func(a admissionJSON) bool { return a.Count == 1 })
		if req.Title != "Blocked X" || req.AddedBy == nil || req.AddedBy.TelegramID != 21 || req.Status != store.AdmissionPending {
			t.Fatalf("request = %+v", req)
		}
		if dbGroup(t, env.AppEnv, x) != nil {
			t.Fatal("blocked group was registered")
		}
		env.TG.AddBot(x, 22)
		if n := waitLeave(t, env.AppEnv, x, 2); n != 2 {
			t.Fatalf("退群提示 count = %d, want 2", n)
		}
		req = waitRequest(t, r, store.AdmissionPending, x, func(a admissionJSON) bool { return a.Count == 2 })
		if req.AddedBy == nil || req.AddedBy.TelegramID != 22 || len(r.requests(t, store.AdmissionPending)) != 1 {
			t.Fatalf("request after second join = %+v", req)
		}
	})

	t.Run("批准后重新拉 bot：群被登记、服务中", func(t *testing.T) {
		code, body := r.decide(t, x, "approve")
		wantStatus(t, "approveAdmissionRequest", code, body, http.StatusOK)
		var e allowlistJSON
		mustJSON(t, body, &e)
		if e.ChatID != x || e.Source != store.AllowlistSourceApproved {
			t.Fatalf("approved entry = %+v", e)
		}
		if _, ok := r.requests(t, store.AdmissionPending)[x]; ok {
			t.Fatal("approved request still pending")
		}
		env.TG.AddBot(x, 21)
		waitRegistered(t, env.AppEnv, x)
		if it := findRootGroup(listAllGroups(t, env.AppEnv, r.c, nil), x); it == nil || !it.Serving {
			t.Fatalf("approved group item = %+v", it)
		}
		stayQuiet(t, env.AppEnv, "leaveChat", x, 2)
	})

	t.Run("拒绝后再拉：照常退群，只在准入已拒绝列表里涨次数；直接批准 409，撤销拒绝回到待批准", func(t *testing.T) {
		newGroupWithAdmins(env.AppEnv, y, "Blocked Y", models.ChatTypeSupergroup, groupOwnerID)
		env.TG.AddBot(y, 21)
		waitLeave(t, env.AppEnv, y, 1)
		waitRequest(t, r, store.AdmissionPending, y, func(a admissionJSON) bool { return a.Count == 1 })
		code, body := r.decide(t, y, "reject")
		wantStatus(t, "rejectAdmissionRequest", code, body, http.StatusNoContent)
		env.TG.AddBot(y, 21)
		waitLeave(t, env.AppEnv, y, 2)
		rej := waitRequest(t, r, store.AdmissionRejected, y, func(a admissionJSON) bool { return a.Count == 2 })
		if rej.Status != store.AdmissionRejected || rej.LastSeenAt.Before(rej.FirstSeenAt) {
			t.Fatalf("rejected request = %+v", rej)
		}
		if _, ok := r.requests(t, store.AdmissionPending)[y]; ok {
			t.Fatal("rejected request is in 准入待批准列表")
		}
		code, body = r.decide(t, y, "approve")
		wantStatus(t, "approve a rejected request", code, body, http.StatusConflict)
		code, body = r.decide(t, y, "restore")
		wantStatus(t, "restoreAdmissionRequest", code, body, http.StatusNoContent)
		if got, ok := r.requests(t, store.AdmissionPending)[y]; !ok || got.Count != 2 {
			t.Fatalf("restored request = %+v (found %v)", got, ok)
		}
		if _, ok := r.requests(t, store.AdmissionRejected)[y]; ok {
			t.Fatal("restored request still in 准入已拒绝列表")
		}
		code, body = r.decide(t, -1005999, "approve")
		wantStatus(t, "approve a missing request", code, body, http.StatusNotFound)
	})

	t.Run("直接填群 ID 加入白名单后拉 bot 正常工作；重复加 409", func(t *testing.T) {
		code, body := r.post(t, "/api/root/allowlist", map[string]int64{"chat_id": z})
		wantStatus(t, "addAllowlistEntry", code, body, http.StatusCreated)
		var e allowlistJSON
		mustJSON(t, body, &e)
		if e.ChatID != z || e.Source != store.AllowlistSourceManual || e.Group != nil {
			t.Fatalf("manual entry = %+v", e)
		}
		code, body = r.post(t, "/api/root/allowlist", map[string]int64{"chat_id": z})
		wantStatus(t, "addAllowlistEntry again", code, body, http.StatusConflict)
		newGroupWithAdmins(env.AppEnv, z, "Manual Z", models.ChatTypeSupergroup, groupOwnerID)
		env.TG.AddBot(z, groupOwnerID)
		waitRegistered(t, env.AppEnv, z)
		stayQuiet(t, env.AppEnv, "leaveChat", z, 0)
		if it := findRootGroup(listAllGroups(t, env.AppEnv, r.c, nil), z); it == nil || !it.Serving {
			t.Fatalf("manual group item = %+v", it)
		}
	})

	t.Run("白名单页面：每条有来源、操作的 Root 和时间", func(t *testing.T) {
		al := r.allowlist(t)
		want := map[int64]string{p1: store.AllowlistSourceModeSwitch, p2: store.AllowlistSourceModeSwitch, x: store.AllowlistSourceApproved, z: store.AllowlistSourceManual}
		for c, src := range want {
			e, ok := al[c]
			if !ok || e.Source != src || e.CreatedBy.TelegramID != rootID || e.CreatedBy.DisplayName == nil || *e.CreatedBy.DisplayName != "u1" || e.CreatedAt.IsZero() {
				t.Fatalf("entry %d = %+v, want source %s by Root", c, e, src)
			}
		}
	})

	t.Run("白名单模式下移出白名单：退群提示后退群", func(t *testing.T) {
		r.remove(t, p1)
		if n := waitLeave(t, env.AppEnv, p1, 1); n != 1 {
			t.Fatalf("退群提示 count = %d", n)
		}
		waitBotStatus(t, env.AppEnv, p1, store.BotStatusLeft)
		code, body := callJSON(t, r.c, http.MethodDelete, r.url("/api/root/allowlist/"+chatPath(p1)), nil)
		wantStatus(t, "remove a missing entry", code, body, http.StatusNotFound)
	})

	t.Run("群迁移：白名单条目和 Bot准入申请都跟到新群 ID", func(t *testing.T) {
		const b, bNew = int64(-5001), int64(-1005005001)
		code, body := r.post(t, "/api/root/allowlist", map[string]int64{"chat_id": b})
		wantStatus(t, "addAllowlistEntry", code, body, http.StatusCreated)
		newGroupWithAdmins(env.AppEnv, b, "Basic B", models.ChatTypeGroup, groupOwnerID)
		env.TG.AddBot(b, groupOwnerID)
		id := waitRegistered(t, env.AppEnv, b).ID
		env.TG.Migrate(b, bNew, false)
		eventually(t, "allowlist entry re-keyed", func() bool {
			al := r.allowlist(t)
			_, oldOK := al[b]
			_, newOK := al[bNew]
			return newOK && !oldOK
		})
		eventually(t, "group re-keyed", func() bool {
			g := dbGroup(t, env.AppEnv, bNew)
			return g != nil && g.ID == id
		})
		if it := findRootGroup(listAllGroups(t, env.AppEnv, r.c, nil), bNew); it == nil || !it.Serving {
			t.Fatalf("migrated allowlisted group = %+v", it)
		}

		const w, wNew = int64(-5002), int64(-1005005002)
		newGroupWithAdmins(env.AppEnv, w, "Basic W", models.ChatTypeGroup, groupOwnerID)
		env.TG.AddBot(w, 21)
		waitLeave(t, env.AppEnv, w, 1)
		waitRequest(t, r, store.AdmissionPending, w, func(a admissionJSON) bool { return a.Count == 1 })
		env.TG.Migrate(w, wNew, true)
		eventually(t, "Bot准入申请 re-keyed", func() bool {
			p := r.requests(t, store.AdmissionPending)
			_, oldOK := p[w]
			got, newOK := p[wNew]
			return newOK && !oldOK && got.Count == 1
		})
	})

	t.Run("切回开放再切回白名单：白名单和准入已拒绝列表都还在；开放模式下移出不退群", func(t *testing.T) {
		code, body := r.decide(t, y, "reject")
		wantStatus(t, "rejectAdmissionRequest", code, body, http.StatusNoContent)
		if added := r.setMode(t, store.AccessModeOpen); added != 0 {
			t.Fatalf("switching to open added %d", added)
		}
		r.remove(t, z)
		stayQuiet(t, env.AppEnv, "leaveChat", z, 0)
		if g := dbGroup(t, env.AppEnv, z); g.BotStatus != store.BotStatusPresent {
			t.Fatal("bot left after removal in 开放模式")
		}
		if added := r.setMode(t, store.AccessModeAllowlist); added != 1 {
			t.Fatalf("added_to_allowlist = %d, want 1 (only Z was missing)", added)
		}
		al := r.allowlist(t)
		for _, c := range []int64{p2, x, z, -1005005001} {
			if _, ok := al[c]; !ok {
				t.Fatalf("allowlist lost %d after switching back", c)
			}
		}
		if al[x].Source != store.AllowlistSourceApproved || al[z].Source != store.AllowlistSourceModeSwitch {
			t.Fatalf("sources after switching back: x %s, z %s", al[x].Source, al[z].Source)
		}
		if _, ok := r.requests(t, store.AdmissionRejected)[y]; !ok {
			t.Fatal("准入已拒绝列表 lost Y after switching back")
		}
	})

	t.Run("非 Root 访问准入接口得到 404", func(t *testing.T) {
		// The owner of an allowlisted group has 登录权限 in 白名单模式, so the 404 comes from authorization.
		c := browserFor(t, env.AppEnv, groupOwnerID)
		for _, p := range []string{"/api/root/access-mode", "/api/root/allowlist", "/api/root/admission-requests?status=pending"} {
			code, body := callJSON(t, c, http.MethodGet, env.BaseURL+p, nil)
			wantStatus(t, "GET "+p+" as non-Root", code, body, http.StatusNotFound)
		}
	})
}

func TestAdmissionLeaveNoticeOff(t *testing.T) {
	env := startGroupsApp(t, groupsAppOpts{Configure: func(c *config.Config) { c.Groups.LeaveNotice = false }})
	r := rootAPI{env: env.AppEnv, c: browserFor(t, env.AppEnv, rootID)}
	r.setMode(t, store.AccessModeAllowlist)
	const n = int64(-1006001)
	newGroupWithAdmins(env.AppEnv, n, "No notice", models.ChatTypeSupergroup, groupOwnerID)
	env.TG.AddBot(n, 21)
	waitLeave(t, env.AppEnv, n, 1)
	stayQuiet(t, env.AppEnv, "sendMessage", n, 0)
	waitRequest(t, r, store.AdmissionPending, n, func(a admissionJSON) bool { return a.Count == 1 })

	const g = int64(-1006002)
	newGroupWithAdmins(env.AppEnv, g, "Listed", models.ChatTypeSupergroup, groupOwnerID)
	code, body := r.post(t, "/api/root/allowlist", map[string]int64{"chat_id": g})
	wantStatus(t, "addAllowlistEntry", code, body, http.StatusCreated)
	env.TG.AddBot(g, groupOwnerID)
	waitRegistered(t, env.AppEnv, g)
	r.remove(t, g)
	waitLeave(t, env.AppEnv, g, 1)
	stayQuiet(t, env.AppEnv, "sendMessage", g, 0)
}

func TestAdmissionLeaveRetry(t *testing.T) {
	const backoff = 2 * time.Second
	env := startGroupsApp(t, groupsAppOpts{Tune: func(o *groups.Options) {
		o.Backoff = backoff
		o.ProbeCooldown = 50 * time.Millisecond
	}})
	r := rootAPI{env: env.AppEnv, c: browserFor(t, env.AppEnv, rootID)}
	r.setMode(t, store.AccessModeAllowlist)
	backedOff := func(chatID int64) bool {
		n, err := env.Valkey.Exists(context.Background(), kv.GroupBackoffKey(chatID)).Result()
		return err == nil && n == 1
	}

	t.Run("退群失败：之后的消息触发再退一次，不再发退群提示，申请次数不变；退避期内不调 leaveChat", func(t *testing.T) {
		const v = int64(-1007101)
		newGroupWithAdmins(env.AppEnv, v, "Sticky", models.ChatTypeSupergroup, groupOwnerID)
		env.TG.FailNext("leaveChat", v, 2, http.StatusInternalServerError, 0)
		env.TG.AddBot(v, 31)
		if n := waitLeave(t, env.AppEnv, v, 1); n != 1 {
			t.Fatalf("退群提示 count = %d", n)
		}
		eventually(t, "backoff after failed leave", func() bool { return backedOff(v) })

		env.TG.PushGroupText(v, groupOwnerID, "during backoff")
		stayQuiet(t, env.AppEnv, "leaveChat", v, 1)
		stayQuiet(t, env.AppEnv, "getChatAdministrators", v, 0)

		eventually(t, "backoff to expire", func() bool { return !backedOff(v) })
		pushUntil(t, env.AppEnv, v, groupOwnerID, "leaveChat", 2)
		eventually(t, "second backoff", func() bool { return backedOff(v) })
		eventually(t, "second backoff to expire", func() bool { return !backedOff(v) })
		pushUntil(t, env.AppEnv, v, groupOwnerID, "leaveChat", 3)
		eventually(t, "bot gone", func() bool {
			g, _ := env.TG.Group(v)
			return g.Bot.Status == models.ChatMemberTypeLeft
		})
		if n := len(chatCalls(env.AppEnv, "sendMessage", v)); n != 1 {
			t.Fatalf("退群提示 sent %d times, want once", n)
		}
		if req := r.requests(t, store.AdmissionPending)[v]; req.Count != 1 || req.AddedBy == nil || req.AddedBy.TelegramID != 31 {
			t.Fatalf("request after retries = %+v", req)
		}
		if dbGroup(t, env.AppEnv, v) != nil {
			t.Fatal("blocked group was registered")
		}
	})

	t.Run("查询发现的非白名单群：第一次发退群提示，第二次不发", func(t *testing.T) {
		const u = int64(-1007102)
		newGroupWithAdmins(env.AppEnv, u, "Pre-existing", models.ChatTypeSupergroup, groupOwnerID)
		env.TG.AddBotSilently(u, groupOwnerID)
		pushUntil(t, env.AppEnv, u, groupOwnerID, "leaveChat", 1)
		if n := waitLeave(t, env.AppEnv, u, 1); n != 1 {
			t.Fatalf("first discovery: 退群提示 count = %d, want 1", n)
		}
		req := waitRequest(t, r, store.AdmissionPending, u, func(a admissionJSON) bool { return a.Count == 1 })
		if req.AddedBy != nil {
			t.Fatalf("拉入者 = %+v, want unknown", req.AddedBy)
		}
		env.TG.AddBotSilently(u, groupOwnerID)
		pushUntil(t, env.AppEnv, u, groupOwnerID, "leaveChat", 2)
		if n := waitLeave(t, env.AppEnv, u, 2); n != 1 {
			t.Fatalf("second discovery: 退群提示 count = %d, want still 1", n)
		}
		if req := r.requests(t, store.AdmissionPending)[u]; req.Count != 1 {
			t.Fatalf("count after second discovery = %d, want 1", req.Count)
		}
	})
}
