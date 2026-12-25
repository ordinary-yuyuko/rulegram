//go:build integration

package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/config"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/testutil"
	"github.com/madousho-ai/madoumaki/internal/testutil/fakellm"
)

const (
	gcKey1       = "sk-group-key-aaaa1111"
	gcKey2       = "sk-group-key-bbbb2222"
	gcPlatKey    = "sk-platform-key-pppp9999"
	gcPlatURL    = "https://platform-secret-host.example/v1"
	gcOtherOwner = int64(21)
)

type gcEnv struct {
	*groupsEnv

	up                        *fakellm.Server
	owner, admin, plain, root *http.Client
	chat, gid, tpl            int64
	onResp                    func(body []byte)
}

type gcResp struct {
	code   int
	body   []byte
	reason string
}

type gcErrJSON struct {
	Detail string `json:"detail"`
	Errors []struct {
		Location string `json:"location"`
		Message  string `json:"message"`
	} `json:"errors"`
}

type gcItemJSON struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Template struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"template"`
	Protocol       string   `json:"protocol"`
	Host           string   `json:"host"`
	KeyLast4       *string  `json:"key_last4"`
	Usable         bool     `json:"usable"`
	UnusableReason *string  `json:"unusable_reason"`
	Retry          *rcRetry `json:"retry"`
	Effective      *rcRetry `json:"effective"`
	Warnings       []string `json:"warnings"`
}

type gcListJSON struct {
	PlatformLLMUpstreams []struct {
		ID             int64   `json:"id"`
		Name           string  `json:"name"`
		Usable         bool    `json:"usable"`
		UnusableReason *string `json:"unusable_reason"`
		Presets        []struct {
			ID int64 `json:"id"`
		} `json:"presets"`
	} `json:"platform_llm_upstreams"`
	Templates []struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		Protocol string `json:"protocol"`
		Host     string `json:"host"`
	} `json:"templates"`
	GroupLLMUpstreams     []gcItemJSON `json:"group_llm_upstreams"`
	GroupLLMUpstreamCount int          `json:"group_llm_upstream_count"`
	GroupLLMUpstreamLimit int          `json:"group_llm_upstream_limit"`
	Delegation            bool         `json:"delegation"`
}

type gcTestJSON struct {
	Result string   `json:"result"`
	Models []string `json:"models"`
}

func gcStart(t *testing.T, chat int64) *gcEnv {
	t.Helper()
	up := fakellm.New(t)
	up.SetKeys(gcKey1, gcKey2)
	up.SetModels(fakellm.ProtocolOpenAI, []string{"m-a", "m-b"})
	ge := &groupsEnv{
		Clock: newTestClock(),
		Wrap:  &wrappedTG{gates: map[int64]chan struct{}{}, entered: make(chan int64, 16), extra: map[int64][]telegram.ChatMember{}},
	}
	ge.AppEnv = testutil.StartApp(t, testutil.AppOptions{
		LLM:       up,
		Configure: func(c *config.Config) { c.Groups.AdminSweepInterval = time.Hour },
		TuneGroups: func(g *groups.Options) {
			g.Clock = ge.Clock.Now
			ge.Wrap.Telegram = g.TG
			g.TG = ge.Wrap
		},
	})
	e := &gcEnv{groupsEnv: ge, up: up, chat: chat}
	e.owner = browserFor(t, ge.AppEnv, groupOwnerID)
	e.admin = browserFor(t, ge.AppEnv, groupAdminID)
	e.plain = browserFor(t, ge.AppEnv, plainUserID)
	e.root = browserFor(t, ge.AppEnv, rootID)
	e.gid = e.addGroup(t, chat, models.ChatTypeSupergroup, groupOwnerID, groupAdminID)
	r := e.call(t, e.root, http.MethodPost, "/api/root/llm-upstream-templates", map[string]any{"name": "BYOK OpenAI", "protocol": "openai-compatible", "base_url": up.OpenAIURL()})
	r.want(t, "createLLMUpstreamTemplate", http.StatusCreated)
	e.tpl = gcID(t, r.body)
	return e
}

func (e *gcEnv) addGroup(t *testing.T, chat int64, typ models.ChatType, owner int64, admins ...int64) int64 {
	t.Helper()
	newGroupWithAdmins(e.AppEnv, chat, "GC "+strconv.FormatInt(-chat, 10), typ, owner, admins...)
	e.TG.AddBot(chat, owner)
	return waitRegistered(t, e.AppEnv, chat).ID
}

func (e *gcEnv) call(t *testing.T, c *http.Client, method, path string, body any) gcResp {
	t.Helper()
	var rd io.Reader
	if body != nil {
		var b []byte
		if s, ok := body.(string); ok {
			b = []byte(s)
		} else {
			var err error
			if b, err = json.Marshal(body); err != nil {
				t.Fatal(err)
			}
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.BaseURL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	r := gcResp{code: resp.StatusCode, body: out, reason: resp.Header.Get("X-Madoumaki-Reason")}
	if e.onResp != nil {
		e.onResp(out)
	}
	for _, k := range []string{gcKey1, gcKey2, gcPlatKey} {
		if bytes.Contains(out, []byte(k)) {
			t.Fatalf("%s %s echoes a key: %s", method, path, out)
		}
	}
	return r
}

func (r gcResp) want(t *testing.T, what string, code int) {
	t.Helper()
	if r.code != code {
		t.Fatalf("%s: status %d, want %d; body %s", what, r.code, code, r.body)
	}
}

func (r gcResp) wantReason(t *testing.T, what string, code int, reason string) {
	t.Helper()
	r.want(t, what, code)
	if r.reason != reason {
		t.Fatalf("%s: reason %q, want %q; body %s", what, r.reason, reason, r.body)
	}
}

func (r gcResp) wantField(t *testing.T, what, location, message string) {
	t.Helper()
	r.wantReason(t, what, http.StatusUnprocessableEntity, "invalid_input")
	var e gcErrJSON
	mustJSON(t, r.body, &e)
	for _, d := range e.Errors {
		if d.Location == location && d.Message == message {
			return
		}
	}
	t.Fatalf("%s: errors %+v lack %s %s", what, e.Errors, location, message)
}

func gcID(t *testing.T, body []byte) int64 {
	t.Helper()
	var v struct {
		ID int64 `json:"id"`
	}
	mustJSON(t, body, &v)
	if v.ID == 0 {
		t.Fatalf("no id in %s", body)
	}
	return v.ID
}

func gcPath(gid int64, rest ...string) string {
	p := "/api/groups/" + strconv.FormatInt(gid, 10) + "/llm-upstreams"
	var pSb221 strings.Builder
	for _, r := range rest {
		pSb221.WriteString("/" + r)
	}
	p += pSb221.String()
	return p
}

func gcIDs(id int64) string { return strconv.FormatInt(id, 10) }

func (e *gcEnv) list(t *testing.T, c *http.Client, gid int64) (gcListJSON, []byte) {
	t.Helper()
	r := e.call(t, c, http.MethodGet, gcPath(gid), nil)
	r.want(t, "listGroupLLMUpstreams", http.StatusOK)
	var l gcListJSON
	mustJSON(t, r.body, &l)
	return l, r.body
}

func (e *gcEnv) create(t *testing.T, c *http.Client, gid int64, name, key string) gcResp {
	t.Helper()
	return e.call(t, c, http.MethodPost, gcPath(gid), map[string]any{"template_id": e.tpl, "name": name, "key": key})
}

func (e *gcEnv) mustCreate(t *testing.T, c *http.Client, gid int64, name, key string) int64 {
	t.Helper()
	r := e.create(t, c, gid, name, key)
	r.want(t, "createGroupLLMUpstream "+name, http.StatusCreated)
	return gcID(t, r.body)
}

func (e *gcEnv) setLimit(t *testing.T, n int) {
	t.Helper()
	e.call(t, e.root, http.MethodPut, "/api/root/llm-upstream-settings", map[string]any{"group_llm_upstream_limit": n}).want(t, "setLLMUpstreamSettings", http.StatusOK)
}

func (e *gcEnv) setTemplateEnabled(t *testing.T, on bool) {
	t.Helper()
	e.call(t, e.root, http.MethodPatch, "/api/root/llm-upstream-templates/"+gcIDs(e.tpl), map[string]any{"enabled": on}).want(t, "updateLLMUpstreamTemplate", http.StatusOK)
}

func (e *gcEnv) modelRequests() []fakellm.Request {
	var out []fakellm.Request
	for _, r := range e.up.Requests() {
		if strings.HasSuffix(r.Path, "/models") {
			out = append(out, r)
		}
	}
	return out
}

func gcFind(l gcListJSON, id int64) *gcItemJSON {
	for i := range l.GroupLLMUpstreams {
		if l.GroupLLMUpstreams[i].ID == id {
			return &l.GroupLLMUpstreams[i]
		}
	}
	return nil
}

func (e *gcEnv) row(t *testing.T, id int64) store.GroupLLMUpstream {
	t.Helper()
	var gc store.GroupLLMUpstream
	if err := e.DB.Where("id = ?", id).Take(&gc).Error; err != nil {
		t.Fatal(err)
	}
	return gc
}

func (e *gcEnv) noPlaintextInDB(t *testing.T) {
	t.Helper()
	var gcs []store.GroupLLMUpstream
	if err := e.DB.Find(&gcs).Error; err != nil {
		t.Fatal(err)
	}
	var chs []store.LLMUpstream
	if err := e.DB.Find(&chs).Error; err != nil {
		t.Fatal(err)
	}
	var blobs [][]byte
	for _, g := range gcs {
		blobs = append(blobs, g.KeyCiphertext, []byte(g.Name))
	}
	for _, c := range chs {
		blobs = append(blobs, c.KeyCiphertext)
	}
	for _, b := range blobs {
		for _, k := range []string{gcKey1, gcKey2, gcPlatKey} {
			if bytes.Contains(b, []byte(k)) {
				t.Fatalf("plaintext %q found in database", k)
			}
		}
	}
}

func (e *gcEnv) platformLLMUpstream(t *testing.T, name string, key bool, presets int) int64 {
	t.Helper()
	body := map[string]any{"name": name, "protocol": "openai-compatible", "base_url": gcPlatURL}
	if key {
		body["key"] = gcPlatKey
	}
	r := e.call(t, e.root, http.MethodPost, "/api/root/llm-upstreams", body)
	r.want(t, "createLLMUpstream", http.StatusCreated)
	id := gcID(t, r.body)
	for i := range presets {
		e.call(t, e.root, http.MethodPost, "/api/root/llm-upstreams/"+gcIDs(id)+"/presets",
			map[string]any{"display_name": "p" + strconv.Itoa(i), "model_id": "m"}).want(t, "createLLMUpstreamPreset", http.StatusCreated)
	}
	return id
}

func TestGroupLLMUpstreams(t *testing.T) {
	const chat = int64(-1005901)

	t.Run("AS1-2 平台LLM上游没有密钥 no_key、没有预设 no_models", func(t *testing.T) {
		e := gcStart(t, chat)
		noKey := e.platformLLMUpstream(t, "nokey", false, 1)
		noModels := e.platformLLMUpstream(t, "nomodels", true, 0)
		ok := e.platformLLMUpstream(t, "ok", true, 1)
		l, _ := e.list(t, e.owner, e.gid)
		want := map[int64]string{noKey: "no_key", noModels: "no_models", ok: ""}
		if len(l.PlatformLLMUpstreams) != 3 {
			t.Fatalf("platform_llm_upstreams = %+v", l.PlatformLLMUpstreams)
		}
		for _, p := range l.PlatformLLMUpstreams {
			got := ""
			if p.UnusableReason != nil {
				got = *p.UnusableReason
			}
			if got != want[p.ID] || p.Usable != (want[p.ID] == "") {
				t.Fatalf("%s: usable=%v reason=%q, want %q", p.Name, p.Usable, got, want[p.ID])
			}
		}
	})

	t.Run("AS3 新建后列表显示模板名、协议、主机、掩码，接口和数据库里都没有明文", func(t *testing.T) {
		e := gcStart(t, chat)
		r := e.create(t, e.owner, e.gid, "我们的", gcKey1)
		r.want(t, "createGroupLLMUpstream", http.StatusCreated)
		id := gcID(t, r.body)
		l, _ := e.list(t, e.owner, e.gid)
		it := gcFind(l, id)
		wantHost := "http://" + e.up.Host()
		if it == nil || it.Name != "我们的" || it.Template.ID != e.tpl || it.Template.Name != "BYOK OpenAI" || it.Protocol != "openai-compatible" ||
			it.Host != wantHost || it.KeyLast4 == nil || *it.KeyLast4 != "1111" || !it.Usable || it.UnusableReason != nil {
			t.Fatalf("item = %+v (host want %s)", it, wantHost)
		}
		if l.GroupLLMUpstreamCount != 1 || l.GroupLLMUpstreamLimit != 10 || l.Delegation {
			t.Fatalf("list = %+v", l)
		}
		e.noPlaintextInDB(t)
	})

	t.Run("AS4 同模板两个并存，同群重名 409", func(t *testing.T) {
		e := gcStart(t, chat)
		e.mustCreate(t, e.owner, e.gid, "a", gcKey1)
		e.mustCreate(t, e.owner, e.gid, "b", gcKey2)
		e.create(t, e.owner, e.gid, "a", gcKey2).wantReason(t, "duplicate", http.StatusConflict, "name_taken")
		if l, _ := e.list(t, e.owner, e.gid); len(l.GroupLLMUpstreams) != 2 || l.GroupLLMUpstreams[0].Template.ID != l.GroupLLMUpstreams[1].Template.ID {
			t.Fatalf("list = %+v", l.GroupLLMUpstreams)
		}
	})

	t.Run("AS5 达到上限 limit_reached，Root 调高后可建", func(t *testing.T) {
		e := gcStart(t, chat)
		e.setLimit(t, 2)
		e.mustCreate(t, e.owner, e.gid, "a", gcKey1)
		e.mustCreate(t, e.owner, e.gid, "b", gcKey1)
		r := e.create(t, e.owner, e.gid, "c", gcKey1)
		r.wantReason(t, "over limit", http.StatusConflict, "limit_reached")
		var er gcErrJSON
		mustJSON(t, r.body, &er)
		if !strings.Contains(er.Detail, "2") {
			t.Fatalf("detail %q does not state the limit", er.Detail)
		}
		e.setLimit(t, 3)
		e.mustCreate(t, e.owner, e.gid, "c", gcKey1)
	})

	t.Run("AS6 上限调到已有数之下，已有的都在且可用", func(t *testing.T) {
		e := gcStart(t, chat)
		for _, n := range []string{"a", "b", "c"} {
			e.mustCreate(t, e.owner, e.gid, n, gcKey1)
		}
		e.setLimit(t, 1)
		l, _ := e.list(t, e.owner, e.gid)
		if len(l.GroupLLMUpstreams) != 3 || l.GroupLLMUpstreamCount != 3 || l.GroupLLMUpstreamLimit != 1 {
			t.Fatalf("list = %+v", l)
		}
		for _, it := range l.GroupLLMUpstreams {
			if !it.Usable {
				t.Fatalf("%s not usable", it.Name)
			}
		}
		e.create(t, e.owner, e.gid, "d", gcKey1).wantReason(t, "over lowered limit", http.StatusConflict, "limit_reached")
	})

	t.Run("AS7 模板不存在或停用 template_unavailable，带 protocol 或 base_url 422", func(t *testing.T) {
		e := gcStart(t, chat)
		e.call(t, e.owner, http.MethodPost, gcPath(e.gid), map[string]any{"template_id": e.tpl + 1000, "name": "x", "key": gcKey1}).
			wantField(t, "missing template", "body.template_id", "template_unavailable")
		e.setTemplateEnabled(t, false)
		e.create(t, e.owner, e.gid, "x", gcKey1).wantField(t, "disabled template", "body.template_id", "template_unavailable")
		e.setTemplateEnabled(t, true)
		for _, extra := range []string{"protocol", "base_url"} {
			body := map[string]any{"template_id": e.tpl, "name": "x", "key": gcKey1, extra: "https://x.example"}
			e.call(t, e.owner, http.MethodPost, gcPath(e.gid), body).want(t, "with "+extra, http.StatusUnprocessableEntity)
		}
		if n := countRows(t, e.AppEnv, &store.GroupLLMUpstream{}, "group_id = ?", e.gid); n != 0 {
			t.Fatalf("%d rows created", n)
		}
	})

	t.Run("AS8 群主没有给平台LLM上游填密钥的接口", func(t *testing.T) {
		e := gcStart(t, chat)
		p := e.platformLLMUpstream(t, "plat", false, 0)
		e.call(t, e.owner, http.MethodPatch, "/api/root/llm-upstreams/"+gcIDs(p), map[string]any{"key": gcKey1}).want(t, "updateLLMUpstream as owner", http.StatusNotFound)
		e.call(t, e.owner, http.MethodPost, "/api/root/llm-upstreams", map[string]any{"name": "x", "protocol": "jev", "base_url": "https://a.example", "key": gcKey1}).
			want(t, "createLLMUpstream as owner", http.StatusNotFound)
		if r, err := store.GetLLMUpstream(context.Background(), e.DB, p); err != nil || len(r.KeyCiphertext) != 0 {
			t.Fatalf("platform LLM upstream = %+v, %v", r, err)
		}
	})

	t.Run("AS9 覆盖密钥后新密钥生效、掩码变化；改名只改名", func(t *testing.T) {
		e := gcStart(t, chat)
		id := e.mustCreate(t, e.owner, e.gid, "a", gcKey1)
		r := e.call(t, e.owner, http.MethodPatch, gcPath(e.gid, gcIDs(id)), map[string]any{"key": gcKey2})
		r.want(t, "overwrite key", http.StatusOK)
		var it gcItemJSON
		mustJSON(t, r.body, &it)
		if it.KeyLast4 == nil || *it.KeyLast4 != "2222" {
			t.Fatalf("after overwrite = %+v", it)
		}
		e.up.SetKeys(gcKey2)
		tr := e.call(t, e.owner, http.MethodPost, gcPath(e.gid, gcIDs(id), "test"), nil)
		tr.want(t, "test", http.StatusOK)
		var res gcTestJSON
		mustJSON(t, tr.body, &res)
		reqs := e.modelRequests()
		if res.Result != "ok" || len(reqs) != 1 || reqs[0].Header.Get("Authorization") != "Bearer "+gcKey2 {
			t.Fatalf("result %+v, requests %d", res, len(reqs))
		}
		before := e.row(t, id)
		r = e.call(t, e.owner, http.MethodPatch, gcPath(e.gid, gcIDs(id)), map[string]any{"name": "renamed"})
		r.want(t, "rename", http.StatusOK)
		after := e.row(t, id)
		if after.Name != "renamed" || !bytes.Equal(before.KeyCiphertext, after.KeyCiphertext) || *after.KeyLast4 != "2222" || *after.TemplateID != *before.TemplateID {
			t.Fatalf("after rename = %+v", after)
		}
		e.call(t, e.owner, http.MethodPatch, gcPath(e.gid, gcIDs(id)), map[string]any{"key": ""}).wantField(t, "empty key", "body.key", "required")
	})

	t.Run("AS10 测试连接请求模板地址并带群的密钥", func(t *testing.T) {
		e := gcStart(t, chat)
		id := e.mustCreate(t, e.owner, e.gid, "a", gcKey1)
		r := e.call(t, e.owner, http.MethodPost, gcPath(e.gid, gcIDs(id), "test"), nil)
		r.want(t, "test", http.StatusOK)
		var res gcTestJSON
		mustJSON(t, r.body, &res)
		reqs := e.modelRequests()
		if res.Result != "ok" || !slices.Equal(res.Models, []string{"m-a", "m-b"}) || len(reqs) != 1 ||
			reqs[0].Path != "/openai/v1/models" || reqs[0].Header.Get("Authorization") != "Bearer "+gcKey1 {
			t.Fatalf("result %+v, requests %+v", res, reqs)
		}
		e.up.SetKeys()
		id2 := e.mustCreate(t, e.owner, e.gid, "b", gcKey2)
		r = e.call(t, e.owner, http.MethodPost, gcPath(e.gid, gcIDs(id2), "test"), nil)
		r.want(t, "test with rejected key", http.StatusOK)
		mustJSON(t, r.body, &res)
		if res.Result != "invalid_key" {
			t.Fatalf("result = %+v", res)
		}
	})

	t.Run("AS11 删除后它和密钥一起消失", func(t *testing.T) {
		e := gcStart(t, chat)
		id := e.mustCreate(t, e.owner, e.gid, "a", gcKey1)
		e.call(t, e.owner, http.MethodDelete, gcPath(e.gid, gcIDs(id)), nil).want(t, "delete", http.StatusNoContent)
		if l, _ := e.list(t, e.owner, e.gid); len(l.GroupLLMUpstreams) != 0 || l.GroupLLMUpstreamCount != 0 {
			t.Fatalf("list = %+v", l)
		}
		if n := countRows(t, e.AppEnv, &store.GroupLLMUpstream{}, "id = ?", id); n != 0 {
			t.Fatal("row still present")
		}
		e.call(t, e.owner, http.MethodDelete, gcPath(e.gid, gcIDs(id)), nil).want(t, "delete again", http.StatusNotFound)
	})

	adminOps := func(e *gcEnv, id int64) []struct {
		name, method, path string
		body               any
	} {
		return []struct {
			name, method, path string
			body               any
		}{
			{"create", http.MethodPost, gcPath(e.gid), map[string]any{"template_id": e.tpl, "name": "by-admin", "key": gcKey2}},
			{"rename", http.MethodPatch, gcPath(e.gid, gcIDs(id)), map[string]any{"name": "admin-renamed"}},
			{"overwrite key", http.MethodPatch, gcPath(e.gid, gcIDs(id)), map[string]any{"key": gcKey2}},
			{"test", http.MethodPost, gcPath(e.gid, gcIDs(id), "test"), nil},
			{"delete", http.MethodDelete, gcPath(e.gid, gcIDs(id)), nil},
		}
	}

	t.Run("AS12 开关关时群管理员能看、五个管理操作 403", func(t *testing.T) {
		e := gcStart(t, chat)
		id := e.mustCreate(t, e.owner, e.gid, "a", gcKey1)
		l, _ := e.list(t, e.admin, e.gid)
		if len(l.GroupLLMUpstreams) != 1 || l.Delegation {
			t.Fatalf("admin list = %+v", l)
		}
		for _, op := range adminOps(e, id) {
			e.call(t, e.admin, op.method, op.path, op.body).want(t, "admin "+op.name, http.StatusForbidden)
		}
		code, g, body := getGroup(t, e.AppEnv, e.admin, e.gid)
		wantStatus(t, "getGroup as admin", code, body, http.StatusOK)
		if slices.Contains(g.AllowedActions, "group.llm_upstreams.manage") || !slices.Contains(g.AllowedActions, "group.llm_upstreams.view") {
			t.Fatalf("allowed_actions = %v", g.AllowedActions)
		}
		if len(e.modelRequests()) != 0 || e.row(t, id).Name != "a" {
			t.Fatal("a rejected operation took effect")
		}
	})

	t.Run("AS13 群主开开关后群管理员可以管理，关掉后又 403，群管理员调开关 403", func(t *testing.T) {
		e := gcStart(t, chat)
		id := e.mustCreate(t, e.owner, e.gid, "a", gcKey1)
		deleg := func(c *http.Client, on bool) gcResp {
			return e.call(t, c, http.MethodPut, "/api/groups/"+gcIDs(e.gid)+"/llm-upstream-delegation", map[string]any{"enabled": on})
		}
		deleg(e.admin, true).want(t, "admin sets delegation", http.StatusForbidden)
		r := deleg(e.owner, true)
		r.want(t, "owner enables delegation", http.StatusOK)
		if !strings.Contains(string(r.body), `"enabled":true`) {
			t.Fatalf("body %s", r.body)
		}
		if l, _ := e.list(t, e.admin, e.gid); !l.Delegation {
			t.Fatal("delegation not shown")
		}
		_, g, _ := getGroup(t, e.AppEnv, e.admin, e.gid)
		if !slices.Contains(g.AllowedActions, "group.llm_upstreams.manage") || slices.Contains(g.AllowedActions, "group.llm_upstreams.delegate") {
			t.Fatalf("allowed_actions = %v", g.AllowedActions)
		}
		want := map[string]int{"create": http.StatusCreated, "rename": http.StatusOK, "overwrite key": http.StatusOK, "test": http.StatusOK, "delete": http.StatusNoContent}
		for _, op := range adminOps(e, id) {
			e.call(t, e.admin, op.method, op.path, op.body).want(t, "admin "+op.name, want[op.name])
		}
		deleg(e.owner, false).want(t, "owner disables delegation", http.StatusOK)
		id2 := e.mustCreate(t, e.owner, e.gid, "b", gcKey1)
		for _, op := range adminOps(e, id2) {
			e.call(t, e.admin, op.method, op.path, op.body).want(t, "admin after disable "+op.name, http.StatusForbidden)
		}
	})

	t.Run("AS14 Root 停用模板后 template_disabled、测试 409 不发请求、改名覆盖仍可，重新启用恢复", func(t *testing.T) {
		e := gcStart(t, chat)
		id := e.mustCreate(t, e.owner, e.gid, "a", gcKey1)
		e.setTemplateEnabled(t, false)
		l, _ := e.list(t, e.owner, e.gid)
		it := gcFind(l, id)
		if it == nil || it.Usable || it.UnusableReason == nil || *it.UnusableReason != "template_disabled" {
			t.Fatalf("item = %+v", it)
		}
		if len(l.Templates) != 0 {
			t.Fatalf("disabled template offered: %+v", l.Templates)
		}
		e.call(t, e.owner, http.MethodPost, gcPath(e.gid, gcIDs(id), "test"), nil).wantReason(t, "test disabled", http.StatusConflict, "template_disabled")
		if n := len(e.modelRequests()); n != 0 {
			t.Fatalf("upstream got %d requests", n)
		}
		e.call(t, e.owner, http.MethodPatch, gcPath(e.gid, gcIDs(id)), map[string]any{"name": "b", "key": gcKey2}).want(t, "edit while disabled", http.StatusOK)
		e.setTemplateEnabled(t, true)
		l, _ = e.list(t, e.owner, e.gid)
		if it := gcFind(l, id); it == nil || !it.Usable || it.UnusableReason != nil || it.Name != "b" || *it.KeyLast4 != "2222" {
			t.Fatalf("after enable = %+v", it)
		}
		r := e.call(t, e.owner, http.MethodPost, gcPath(e.gid, gcIDs(id), "test"), nil)
		r.want(t, "test after enable", http.StatusOK)
		var res gcTestJSON
		mustJSON(t, r.body, &res)
		if res.Result != "ok" {
			t.Fatalf("result = %+v (cooldown must not have been taken while disabled)", res)
		}
	})

	t.Run("AS15 另一个群看不到也用不了本群的群自带LLM上游", func(t *testing.T) {
		e := gcStart(t, chat)
		id := e.mustCreate(t, e.owner, e.gid, "a", gcKey1)
		other := browserFor(t, e.AppEnv, gcOtherOwner)
		g2 := e.addGroup(t, -1005902, models.ChatTypeSupergroup, gcOtherOwner)
		e.mustCreate(t, other, g2, "theirs", gcKey2)
		l, _ := e.list(t, other, g2)
		if len(l.GroupLLMUpstreams) != 1 || l.GroupLLMUpstreams[0].Name != "theirs" {
			t.Fatalf("other group's list = %+v", l.GroupLLMUpstreams)
		}
		for _, op := range []struct {
			method, path string
			body         any
		}{
			{http.MethodPatch, gcPath(g2, gcIDs(id)), map[string]any{"name": "stolen"}},
			{http.MethodDelete, gcPath(g2, gcIDs(id)), nil},
			{http.MethodPost, gcPath(g2, gcIDs(id), "test"), nil},
		} {
			e.call(t, other, op.method, op.path, op.body).want(t, op.method+" "+op.path, http.StatusNotFound)
		}
		e.call(t, other, http.MethodGet, gcPath(e.gid), nil).want(t, "list foreign group", http.StatusNotFound)
		e.call(t, other, http.MethodPatch, gcPath(e.gid, gcIDs(id)), map[string]any{"name": "stolen"}).want(t, "patch via foreign group", http.StatusNotFound)
		if r := e.row(t, id); r.Name != "a" || len(e.modelRequests()) != 0 {
			t.Fatalf("row = %+v", r)
		}
	})

	t.Run("AS16 密文复制到另一行后解不开：内部错误且不发请求", func(t *testing.T) {
		e := gcStart(t, chat)
		a := e.mustCreate(t, e.owner, e.gid, "a", gcKey1)
		b := e.mustCreate(t, e.owner, e.gid, "b", gcKey2)
		ct := e.row(t, a).KeyCiphertext
		if err := e.DB.Model(&store.GroupLLMUpstream{}).Where("id = ?", b).Update("key_ciphertext", ct).Error; err != nil {
			t.Fatal(err)
		}
		e.call(t, e.owner, http.MethodPost, gcPath(e.gid, gcIDs(b), "test"), nil).want(t, "test copied group key", http.StatusServiceUnavailable)
		p := e.platformLLMUpstream(t, "plat", true, 1)
		if err := e.DB.Model(&store.LLMUpstream{}).Where("id = ?", p).Update("key_ciphertext", ct).Error; err != nil {
			t.Fatal(err)
		}
		e.call(t, e.root, http.MethodPost, "/api/root/llm-upstreams/"+gcIDs(p)+"/test", nil).want(t, "test copied platform key", http.StatusServiceUnavailable)
		if n := len(e.up.Requests()); n != 0 {
			t.Fatalf("upstream got %d requests", n)
		}
	})

	t.Run("AS17 群LLM上游页没有平台LLM上游的 base_url 和掩码，模板和群自带LLM上游显示主机", func(t *testing.T) {
		e := gcStart(t, chat)
		e.platformLLMUpstream(t, "plat", true, 1)
		e.mustCreate(t, e.owner, e.gid, "a", gcKey1)
		l, body := e.list(t, e.owner, e.gid)
		s := string(body)
		for _, bad := range []string{"platform-secret-host", `"base_url"`, "9999", `"has_key"`, `"extra_params"`} {
			if strings.Contains(s, bad) {
				t.Fatalf("list contains %s: %s", bad, s)
			}
		}
		host := "http://" + e.up.Host()
		if len(l.Templates) != 1 || l.Templates[0].Host != host || l.GroupLLMUpstreams[0].Host != host {
			t.Fatalf("hosts: %+v %+v", l.Templates, l.GroupLLMUpstreams)
		}
	})

	t.Run("AS18 Root 不在名单里也能查看和管理，看不到明文", func(t *testing.T) {
		e := gcStart(t, chat)
		e.mustCreate(t, e.owner, e.gid, "a", gcKey1)
		l, _ := e.list(t, e.root, e.gid)
		if len(l.GroupLLMUpstreams) != 1 {
			t.Fatalf("root list = %+v", l)
		}
		id := e.mustCreate(t, e.root, e.gid, "by-root", gcKey2)
		e.call(t, e.root, http.MethodPatch, gcPath(e.gid, gcIDs(id)), map[string]any{"name": "root-renamed", "key": gcKey1}).want(t, "root update", http.StatusOK)
		e.call(t, e.root, http.MethodPost, gcPath(e.gid, gcIDs(id), "test"), nil).want(t, "root test", http.StatusOK)
		e.call(t, e.root, http.MethodPut, "/api/groups/"+gcIDs(e.gid)+"/llm-upstream-delegation", map[string]any{"enabled": true}).want(t, "root delegation", http.StatusOK)
		e.call(t, e.root, http.MethodDelete, gcPath(e.gid, gcIDs(id)), nil).want(t, "root delete", http.StatusNoContent)
		e.call(t, e.plain, http.MethodGet, gcPath(e.gid), nil).want(t, "plain user list", http.StatusNotFound)
	})

	t.Run("MS7 群自带LLM上游的重试那一组", func(t *testing.T) {
		e := gcStart(t, chat)
		e.platformLLMUpstream(t, "plat", true, 1)
		var it gcItemJSON
		r := e.call(t, e.owner, http.MethodPost, gcPath(e.gid), map[string]any{"template_id": e.tpl, "name": "r", "key": gcKey1, "retry": rcR(nil, 1, nil)})
		r.want(t, "create with retry", http.StatusCreated)
		mustJSON(t, r.body, &it)
		if it.Retry.String() != "null/1/null" || it.Effective.String() != "30000/1/1000" || it.Warnings == nil || len(it.Warnings) != 0 {
			t.Fatalf("created %s %s %v", it.Retry, it.Effective, it.Warnings)
		}
		r = e.call(t, e.owner, http.MethodPatch, gcPath(e.gid, gcIDs(it.ID)), map[string]any{"name": "r2"})
		r.want(t, "rename", http.StatusOK)
		mustJSON(t, r.body, &it)
		if it.Retry.String() != "null/1/null" {
			t.Fatalf("rename changed retry: %s", it.Retry)
		}
		r = e.call(t, e.owner, http.MethodPatch, gcPath(e.gid, gcIDs(it.ID)), map[string]any{"retry": rcR(60000, 2, nil)})
		r.want(t, "warn", http.StatusOK)
		mustJSON(t, r.body, &it)
		if it.Retry.String() != "60000/2/null" || len(it.Warnings) != 1 || it.Warnings[0] != llmupstreams.WarningRetriesExceedTaskTimeout {
			t.Fatalf("warn %s %v", it.Retry, it.Warnings)
		}
		l, raw := e.list(t, e.owner, e.gid)
		if g := gcFind(l, it.ID); g == nil || len(g.Warnings) != 1 || g.Effective.String() != "60000/2/1000" {
			t.Fatalf("list item %+v", g)
		}
		var plat struct {
			PlatformLLMUpstreams []map[string]any `json:"platform_llm_upstreams"`
		}
		mustJSON(t, raw, &plat)
		for _, p := range plat.PlatformLLMUpstreams {
			for _, k := range []string{"retry", "effective", "warnings"} {
				if _, ok := p[k]; ok {
					t.Fatalf("platform LLM upstream exposes %s: %v", k, p)
				}
			}
		}
		for _, c := range []struct {
			body     map[string]any
			location string
		}{
			{rcR(999, nil, nil), "body.retry.timeout_ms"},
			{rcR(120001, nil, nil), "body.retry.timeout_ms"},
			{rcR(nil, -1, nil), "body.retry.max_retries"},
			{rcR(nil, 6, nil), "body.retry.max_retries"},
			{rcR(nil, nil, 99), "body.retry.retry_backoff_ms"},
			{rcR(nil, nil, 30001), "body.retry.retry_backoff_ms"},
		} {
			e.call(t, e.owner, http.MethodPatch, gcPath(e.gid, gcIDs(it.ID)), map[string]any{"retry": c.body}).wantField(t, "out of range", c.location, "out_of_range")
		}
		e.call(t, e.owner, http.MethodPost, gcPath(e.gid), map[string]any{"template_id": e.tpl, "name": "bad", "key": gcKey1, "retry": rcR(nil, 6, nil)}).
			wantField(t, "create out of range", "body.retry.max_retries", "out_of_range")
		e.call(t, e.admin, http.MethodPatch, gcPath(e.gid, gcIDs(it.ID)), map[string]any{"retry": rcR(nil, 0, nil)}).want(t, "admin without manage", http.StatusForbidden)
		r = e.call(t, e.owner, http.MethodPatch, gcPath(e.gid, gcIDs(it.ID)), map[string]any{"retry": rcR(nil, nil, nil)})
		r.want(t, "clear", http.StatusOK)
		mustJSON(t, r.body, &it)
		if it.Retry.String() != "null/null/null" || it.Effective.String() != "30000/0/1000" || len(it.Warnings) != 0 {
			t.Fatalf("cleared %s %s %v", it.Retry, it.Effective, it.Warnings)
		}
	})

	t.Run("MS7 群这边不返回平台LLM上游的限流", func(t *testing.T) {
		e := gcStart(t, chat)
		p := e.platformLLMUpstream(t, "plat", true, 1)
		e.call(t, e.root, http.MethodPatch, "/api/root/llm-upstreams/"+gcIDs(p), map[string]any{"limits": rcL(97, 5843)}).want(t, "set limits", http.StatusOK)
		_, raw := e.list(t, e.owner, e.gid)
		m7NoLeak(t, raw, `":97,`, `":97}`, `":5843,`, `":5843}`)
	})

	t.Run("MS7 额度为 0：例外是 0 才不可用，默认额度 0 照常可用，群这边不返回默认额度和别的群的例外", func(t *testing.T) {
		e := gcStart(t, chat)
		other := e.addGroup(t, chat-1, models.ChatTypeSupergroup, gcOtherOwner)
		zero := e.platformLLMUpstream(t, "zero", true, 1)
		dflt := e.platformLLMUpstream(t, "dflt", true, 1)
		e.call(t, e.root, http.MethodPatch, "/api/root/llm-upstreams/"+gcIDs(zero), map[string]any{"quota": rcQ("calls", "week", 918273645546)}).want(t, "set default", http.StatusOK)
		e.call(t, e.root, http.MethodPatch, "/api/root/llm-upstreams/"+gcIDs(dflt), map[string]any{"quota": rcQ("calls", "week", 0)}).want(t, "set default 0", http.StatusOK)
		qp := func(id, gid int64) string {
			return "/api/root/llm-upstreams/" + gcIDs(id) + "/group-quotas/" + gcIDs(gid)
		}
		e.call(t, e.root, http.MethodPut, qp(zero, e.gid), rcQ(nil, nil, 0)).want(t, "exception 0", http.StatusOK)
		e.call(t, e.root, http.MethodPut, qp(zero, other), rcQ("tokens", "month", 564738291827)).want(t, "other group's exception", http.StatusOK)
		l, raw := e.list(t, e.owner, e.gid)
		for _, p := range l.PlatformLLMUpstreams {
			switch p.ID {
			case zero:
				if p.Usable || p.UnusableReason == nil || *p.UnusableReason != llmupstreams.ReasonQuotaZero {
					t.Fatalf("zero: %+v", p)
				}
			case dflt:
				if !p.Usable || p.UnusableReason != nil {
					t.Fatalf("default 0: %+v", p)
				}
			}
		}
		m7NoLeak(t, raw, "918273645546", "564738291827")
		if l, _ := e.list(t, e.root, other); len(l.PlatformLLMUpstreams) != 2 || !l.PlatformLLMUpstreams[0].Usable || !l.PlatformLLMUpstreams[1].Usable {
			t.Fatalf("other group: %+v", l.PlatformLLMUpstreams)
		}

		r := e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/blueprint-options", nil)
		r.want(t, "options", http.StatusOK)
		var o struct {
			LLMUpstreams struct {
				Platform []struct {
					ID     int64   `json:"id"`
					Usable bool    `json:"usable"`
					Reason *string `json:"reason"`
				} `json:"platform"`
			} `json:"llm_upstreams"`
		}
		mustJSON(t, r.body, &o)
		for _, p := range o.LLMUpstreams.Platform {
			if (p.ID == zero) != (!p.Usable && p.Reason != nil && *p.Reason == llmupstreams.ReasonQuotaZero) {
				t.Fatalf("options: %+v", p)
			}
		}
		for _, v := range []string{"918273645546", "564738291827", "max_concurrency", "per_minute"} {
			if strings.Contains(string(r.body), v) {
				t.Fatalf("options leak %s", v)
			}
		}
	})

	t.Run("边界情况 1 群迁移合并两行时新行上的群自带LLM上游被级联删除，用量记录保留", func(t *testing.T) {
		const old, newID = int64(-5903), int64(-1005903)
		e := gcStart(t, chat)
		oldID := e.addGroup(t, old, models.ChatTypeGroup, groupOwnerID, groupAdminID)
		e.TG.MigrateSilently(old, newID)
		e.TG.AddBot(newID, groupOwnerID)
		var newRow *store.Group
		eventually(t, "new chat ID registered as its own row", func() bool {
			newRow = dbGroup(t, e.AppEnv, newID)
			return newRow != nil && newRow.ID != oldID
		})
		eventually(t, "owner in new row's 群管理名单", func() bool {
			return countRows(t, e.AppEnv, &store.GroupAdmin{}, "group_id = ? AND telegram_id = ?", newRow.ID, groupOwnerID) == 1
		})
		gc := e.mustCreate(t, e.owner, newRow.ID, "on-new-row", gcKey1)
		u := store.UsageRecord{At: time.Now().UTC(), GroupID: newRow.ID, LLMUpstreamKind: "group", LLMUpstreamID: gc, RequestedModel: "m", KeyType: "group", Outcome: "ok"}
		if err := e.DB.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
		code, r, body := refreshGroup(t, e.AppEnv, e.owner, oldID)
		wantStatus(t, "refresh old row", code, body, http.StatusOK)
		if r.Group.ID != oldID || r.Group.ChatID != newID {
			t.Fatalf("refresh = %+v", r)
		}
		if g := dbGroup(t, e.AppEnv, newID); g == nil || g.ID != oldID {
			t.Fatalf("merged row = %+v", g)
		}
		if n := countRows(t, e.AppEnv, &store.GroupLLMUpstream{}, "group_id = ?", newRow.ID); n != 0 {
			t.Fatalf("%d group LLM upstreams survive on the deleted row", n)
		}
		if n := countRows(t, e.AppEnv, &store.UsageRecord{}, "id = ?", u.ID); n != 1 {
			t.Fatal("usage record was deleted")
		}
		if l, _ := e.list(t, e.owner, oldID); len(l.GroupLLMUpstreams) != 0 {
			t.Fatalf("merged group's LLM upstreams = %+v", l.GroupLLMUpstreams)
		}
	})
}
