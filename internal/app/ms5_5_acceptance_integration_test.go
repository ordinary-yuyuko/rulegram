//go:build integration

package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/enrich"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
	"github.com/madousho-ai/madoumaki/internal/testutil/fakellm"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketme"
)

var m55Items = []string{"references", "public_pages", "images", "personal_channel", "image_storage"}

type m55Seen struct {
	mu    sync.Mutex
	resps [][]byte
}

// m55Start is plStart that also keeps every API response body for m55NoToken.
func m55Start(t *testing.T, chat int64, tune func(*testutil.AppOptions)) (*plEnv, *m55Seen) {
	t.Helper()
	e := plStart(t, chat, models.ChatTypeSupergroup, tune)
	seen := &m55Seen{}
	e.onResp = func(b []byte) {
		seen.mu.Lock()
		seen.resps = append(seen.resps, b)
		seen.mu.Unlock()
	}
	return e, seen
}

func m55Set(set map[string]bool) map[string]any {
	out := map[string]any{}
	for _, it := range m55Items {
		out[it] = set[it]
	}
	return out
}

func m55Grants(t *testing.T, e *plEnv, c *http.Client, set map[string]bool) gcResp {
	t.Helper()
	return e.call(t, c, http.MethodPut, "/api/root/grants", m55Set(set))
}

// exceptions: a missing item falls back to the default.
func m55GroupGrants(t *testing.T, e *plEnv, c *http.Client, groupID int64, exceptions map[string]bool) gcResp {
	t.Helper()
	body := map[string]any{}
	for _, it := range m55Items {
		if v, ok := exceptions[it]; ok {
			body[it] = v
		} else {
			body[it] = nil
		}
	}
	return e.call(t, c, http.MethodPut, "/api/root/groups/"+gcIDs(groupID)+"/grants", body)
}

func m55Source(event string, switches map[string]bool) map[string]any {
	cfg := map[string]any{"event": event, "sender_profile": switches["sender_profile"]}
	if event == "message" {
		cfg["edits"] = false
		cfg["exclude"] = map[string]any{"admins": false, "bots": false, "channel_forwards": false}
	} else {
		cfg["exclude"] = map[string]any{"bots": false, "added_by_admins": false}
	}
	for k, v := range switches {
		if k != "sender_profile" {
			cfg[k] = v
		}
	}
	return map[string]any{"id": "src", "kind": "event_source", "ref": "src", "name": "消息源", "position": map[string]any{"x": 0, "y": 0}, "config": cfg}
}

// m55Golden compares the last request fakellm got for protocol (jev, openai or anthropic) with the SC-002 golden body.
func m55Golden(t *testing.T, e *plEnv, protocol string) {
	t.Helper()
	var body []byte
	for _, r := range e.up.Requests() {
		if r.Method == http.MethodPost && strings.HasPrefix(r.Path, "/"+protocol) {
			body = r.Body
		}
	}
	if body == nil {
		t.Fatalf("no %s request", protocol)
	}
	m55GoldenFile(t, protocol+".json", body)
}

func m55NoToken(t *testing.T, e *plEnv, seen *m55Seen) {
	t.Helper()
	tok := []byte(faketg.Token)
	where := map[string][]byte{"log": []byte(e.log.String()), "valkey": []byte(e.valkeyDump(t))}
	var recs []store.ExecutionRecord
	if err := e.DB.Find(&recs).Error; err != nil {
		t.Fatal(err)
	}
	where["execution_records"], _ = json.Marshal(recs) //nolint:musttag // test-only dump of the whole value; field names are fine as keys
	var usage []store.UsageRecord
	if err := e.DB.Find(&usage).Error; err != nil {
		t.Fatal(err)
	}
	where["usage_records"], _ = json.Marshal(usage) //nolint:musttag // test-only dump of the whole value; field names are fine as keys
	seen.mu.Lock()
	where["responses"] = bytes.Join(seen.resps, []byte("\n"))
	seen.mu.Unlock()
	for name, b := range where {
		if n := bytes.Count(b, tok); n != 0 {
			t.Fatalf("bot token appears %d times in %s", n, name)
		}
	}
}

type m55Options struct {
	Grants map[string]bool `json:"grants"`
}

func m55OptionsGrants(t *testing.T, e *plEnv, c *http.Client, groupID int64) map[string]bool {
	t.Helper()
	r := e.call(t, c, http.MethodGet, "/api/groups/"+gcIDs(groupID)+"/blueprint-options", nil)
	r.want(t, "getBlueprintOptions", http.StatusOK)
	var o m55Options
	mustJSON(t, r.body, &o)
	if len(o.Grants) != len(m55Items) {
		t.Fatalf("grants %v", o.Grants)
	}
	return o.Grants
}

type m55Problem struct {
	Location string `json:"location"`
	Code     string `json:"code"`
	Param    string `json:"param"`
}

func m55Check(t *testing.T, e *plEnv, g map[string]any) []m55Problem {
	t.Helper()
	r := e.call(t, e.owner, http.MethodPost, "/api/groups/"+gcIDs(e.gid)+"/blueprint-check", map[string]any{"graph": g})
	r.want(t, "checkBlueprintGraph", http.StatusOK)
	var out struct {
		Errors   []m55Problem `json:"errors"`
		Warnings []m55Problem `json:"warnings"`
	}
	mustJSON(t, r.body, &out)
	if len(out.Errors) != 0 {
		t.Fatalf("errors %+v", out.Errors)
	}
	return out.Warnings
}

func m55Has(ws []m55Problem, code, location, param string) bool {
	for _, w := range ws {
		if w.Code == code && w.Location == location && w.Param == param {
			return true
		}
	}
	return false
}

func m55Enrichment(t *testing.T, tr records.Trace) records.Enrichment {
	t.Helper()
	if tr.Enrichment == nil {
		t.Fatal("trace has no enrichment")
	}
	return *tr.Enrichment
}

func m55Mat(t *testing.T, tr records.Trace) string {
	t.Helper()
	for _, st := range tr.Steps {
		if st.Decision != nil && len(st.Decision.Material) > 0 {
			return string(st.Decision.Material)
		}
	}
	t.Fatalf("no decision material in %+v", tr.Steps)
	return ""
}

func m55LookupCalls(e *plEnv, name string) int {
	n := 0
	for _, c := range e.TG.Calls("getChat") {
		id := c.Params["chat_id"]
		if strings.HasPrefix(id, "@") && (name == "" || strings.EqualFold(id, "@"+name)) {
			n++
		}
	}
	return n
}

func m55Use(tr records.Trace, kind, target string) (records.ProfileUse, bool) {
	for _, u := range tr.Profiles {
		if u.Kind == kind && u.Target == target {
			return u, true
		}
	}
	return records.ProfileUse{}, false
}

func m55Mention(text string, names ...string) models.Message {
	m := models.Message{Text: text}
	for _, n := range names {
		if i := strings.Index(text, "@"+n); i >= 0 {
			m.Entities = append(m.Entities, models.MessageEntity{Type: models.MessageEntityTypeMention, Offset: i, Length: len(n) + 1})
		}
	}
	return m
}

func m55Channels(e *plEnv) {
	e.TG.SetChatUsername(-1007001, "ch_a")
	e.TG.SetChatDescription(-1007001, "联系 @ch_b")
	e.TG.SetChatUsername(-1007002, "ch_b")
	e.TG.SetChatDescription(-1007002, "更多 @ch_c")
	e.TG.SetChatUsername(-1007003, "ch_c")
	e.TG.SetChatDescription(-1007003, "终点")
}

var m55RefsOn = map[string]bool{"references": true, "public_pages": true, "sender_profile": true}

func TestMS55Acceptance(t *testing.T) {
	t.Run("US4/defaults_off", func(t *testing.T) {
		e, seen := m55Start(t, -1005541, nil)
		for it, on := range m55OptionsGrants(t, e, e.owner, e.gid) {
			if on {
				t.Fatalf("%s granted on a new instance", it)
			}
		}
		ws := m55Check(t, e, e.jevChain("x", m55Source("message", map[string]bool{"references": true})))
		if !m55Has(ws, "not_granted", "nodes/src/config/references", "references") {
			t.Fatalf("warnings %+v", ws)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US4/default_and_exception", func(t *testing.T) {
		e, seen := m55Start(t, -1005542, nil)
		g2 := e.addGroup(t, -1005543, models.ChatTypeSupergroup, groupOwnerID, groupAdminID)
		m55Grants(t, e, e.root, map[string]bool{"references": true}).want(t, "setGrantDefaults", http.StatusOK)
		r := e.call(t, e.root, http.MethodGet, "/api/root/grants", nil)
		r.want(t, "getGrantDefaults", http.StatusOK)
		var d map[string]bool
		mustJSON(t, r.body, &d)
		if len(d) != 5 || !d["references"] || d["images"] {
			t.Fatalf("defaults %v", d)
		}
		if !m55OptionsGrants(t, e, e.owner, e.gid)["references"] || !m55OptionsGrants(t, e, e.owner, g2)["references"] {
			t.Fatal("default not applied to both groups")
		}
		r = m55GroupGrants(t, e, e.root, e.gid, map[string]bool{"references": false})
		r.want(t, "setGroupGrants", http.StatusOK)
		if m55OptionsGrants(t, e, e.owner, e.gid)["references"] || !m55OptionsGrants(t, e, e.owner, g2)["references"] {
			t.Fatal("exception not applied to G1 only")
		}

		r = e.call(t, e.root, http.MethodGet, "/api/root/groups/"+gcIDs(e.gid)+"/grants", nil)
		r.want(t, "getGroupGrants", http.StatusOK)
		var gg struct {
			Exceptions map[string]*bool `json:"exceptions"`
			Defaults   map[string]bool  `json:"defaults"`
			Effective  map[string]bool  `json:"effective"`
			Custom     bool             `json:"custom"`
		}
		mustJSON(t, r.body, &gg)
		if len(gg.Exceptions) != 5 || gg.Exceptions["references"] == nil || *gg.Exceptions["references"] || gg.Exceptions["images"] != nil {
			t.Fatalf("exceptions %s", r.body)
		}
		if !gg.Defaults["references"] || gg.Effective["references"] || !gg.Custom {
			t.Fatalf("group grants %s", r.body)
		}
		r = e.call(t, e.root, http.MethodGet, "/api/root/groups/"+gcIDs(g2)+"/grants", nil)
		r.want(t, "getGroupGrants G2", http.StatusOK)
		mustJSON(t, r.body, &gg)
		if gg.Custom || !gg.Effective["references"] || gg.Exceptions["references"] != nil {
			t.Fatalf("G2 grants %s", r.body)
		}

		r = e.call(t, e.root, http.MethodGet, "/api/root/groups", nil)
		r.want(t, "listAllGroups", http.StatusOK)
		var list struct {
			Items []struct {
				ID           int64 `json:"id"`
				GrantsCustom bool  `json:"grants_custom"`
			} `json:"items"`
		}
		mustJSON(t, r.body, &list)
		got := map[int64]bool{}
		for _, it := range list.Items {
			got[it.ID] = it.GrantsCustom
		}
		if !got[e.gid] || got[g2] {
			t.Fatalf("grants_custom %v", got)
		}
		m55NoToken(t, e, seen)
	})

	// The shared env must stop before later subtests: with a real Valkey every env shares one queue, and a live worker from an earlier env would take their tasks.
	t.Run("US4", func(t *testing.T) {
		revoked, revokedSeen := m55Start(t, -1005544, nil)
		var revokedID int64
		t.Run("revoke_takes_effect", func(t *testing.T) {
			e, seen := revoked, revokedSeen
			m55Grants(t, e, e.root, map[string]bool{"images": true}).want(t, "setGrantDefaults", http.StatusOK)
			id, _ := e.only(t, e.jevChain("x", m55Source("message", map[string]bool{"images": true})))
			revokedID = id

			e.push(models.Message{Text: "第一条"})
			if en := m55Enrichment(t, e.latest(t, 1).Trace); en.Images != records.EnrichmentOn || en.References != records.EnrichmentOff {
				t.Fatalf("enrichment %+v", en)
			}

			m55Grants(t, e, e.root, map[string]bool{}).want(t, "setGrantDefaults", http.StatusOK)
			e.push(models.Message{Text: "第二条"})
			if en := m55Enrichment(t, e.latest(t, 2).Trace); en.Images != records.EnrichmentNotGranted {
				t.Fatalf("enrichment %+v", en)
			}
			m55NoToken(t, e, seen)
		})

		t.Run("save_turns_off", func(t *testing.T) {
			e, seen, id := revoked, revokedSeen, revokedID
			if id == 0 {
				t.Skip("needs US4/revoke_takes_effect")
			}
			g := e.jevChain("y", m55Source("message", map[string]bool{"images": true}))
			r := e.bpSave(t, e.owner, id, 2, g)
			r.want(t, "saveBlueprintVersion", http.StatusCreated)
			var saved struct {
				Version struct {
					Version int `json:"version"`
				} `json:"version"`
				Warnings  []m55Problem `json:"warnings"`
				TurnedOff []struct {
					NodeID string `json:"node_id"`
					Field  string `json:"field"`
				} `json:"turned_off"`
			}
			mustJSON(t, r.body, &saved)
			if len(saved.TurnedOff) != 1 || saved.TurnedOff[0].NodeID != "src" || saved.TurnedOff[0].Field != "images" {
				t.Fatalf("turned_off %s", r.body)
			}
			for _, w := range saved.Warnings {
				if w.Code == "not_granted" {
					t.Fatalf("warnings %+v", saved.Warnings)
				}
			}
			r = e.call(t, e.owner, http.MethodGet, bpPath(e.gid, gcIDs(id), "versions", gcIDs(int64(saved.Version.Version))), nil)
			r.want(t, "getBlueprintVersion", http.StatusOK)
			var v struct {
				Graph struct {
					Nodes []struct {
						ID     string         `json:"id"`
						Config map[string]any `json:"config"`
					} `json:"nodes"`
				} `json:"graph"`
			}
			mustJSON(t, r.body, &v)
			for _, n := range v.Graph.Nodes {
				if n.ID == "src" && n.Config["images"] != false {
					t.Fatalf("saved source config %v", n.Config)
				}
			}
			var b store.Blueprint
			if err := e.DB.First(&b, id).Error; err != nil {
				t.Fatal(err)
			}
			if strings.Contains(b.SourceConfig, `"images":true`) {
				t.Fatalf("source_config %s", b.SourceConfig)
			}
			m55NoToken(t, e, seen)
		})
	})

	t.Run("US4/save_turns_off_order", func(t *testing.T) {
		e, seen := m55Start(t, -1005545, nil)
		d := e.bpCreate(t, e.owner, "s")
		r := e.bpSave(t, e.owner, d.ID, 1, e.jevChain("x", m55Source("message", map[string]bool{"images": true, "references": true})))
		r.want(t, "saveBlueprintVersion", http.StatusCreated)
		var saved struct {
			TurnedOff []map[string]string `json:"turned_off"`
		}
		mustJSON(t, r.body, &saved)
		want := []map[string]string{{"node_id": "src", "field": "references"}, {"node_id": "src", "field": "images"}}
		if len(saved.TurnedOff) != 2 || saved.TurnedOff[0]["field"] != want[0]["field"] || saved.TurnedOff[1]["field"] != want[1]["field"] {
			t.Fatalf("turned_off %s", r.body)
		}
		r = e.bpSave(t, e.owner, d.ID, 2, e.jevChain("x", m55Source("message", nil)))
		r.want(t, "saveBlueprintVersion", http.StatusCreated)
		mustJSON(t, r.body, &saved)
		if saved.TurnedOff == nil || len(saved.TurnedOff) != 0 {
			t.Fatalf("turned_off %s", r.body)
		}
		r = e.call(t, e.owner, http.MethodPost, bpPath(e.gid), map[string]any{"name": "n", "event": "message"})
		r.want(t, "createBlueprint", http.StatusCreated)
		if !bytes.Contains(r.body, []byte(`"turned_off":[]`)) {
			t.Fatalf("create %s", r.body)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US4/check_warns", func(t *testing.T) {
		e, seen := m55Start(t, -1005546, nil)
		m55Grants(t, e, e.root, map[string]bool{"references": true}).want(t, "setGrantDefaults", http.StatusOK)
		ws := m55Check(t, e, e.jevChain("x", m55Source("message", map[string]bool{"images": true, "references": true})))
		if !m55Has(ws, "not_granted", "nodes/src/config/images", "images") || m55Has(ws, "not_granted", "nodes/src/config/references", "references") {
			t.Fatalf("warnings %+v", ws)
		}
		m55NoToken(t, e, seen)
	})

	// Every /api/root operation answers a non-root caller 404, not the 403 contracts/http-api.md names.
	t.Run("US4/permissions", func(t *testing.T) {
		e, seen := m55Start(t, -1005547, nil)
		e.call(t, e.owner, http.MethodGet, "/api/root/grants", nil).want(t, "getGrantDefaults as owner", http.StatusNotFound)
		m55Grants(t, e, e.owner, map[string]bool{"images": true}).want(t, "setGrantDefaults as owner", http.StatusNotFound)
		e.call(t, e.owner, http.MethodGet, "/api/root/groups/"+gcIDs(e.gid)+"/grants", nil).want(t, "getGroupGrants as owner", http.StatusNotFound)
		m55GroupGrants(t, e, e.owner, e.gid, map[string]bool{"images": true}).want(t, "setGroupGrants as owner", http.StatusNotFound)
		m55GroupGrants(t, e, e.root, 999999, nil).want(t, "setGroupGrants unknown group", http.StatusNotFound)
		m55NoToken(t, e, seen)
	})

	t.Run("US1/profiles_and_links", func(t *testing.T) {
		e, seen := m55Start(t, -1005551, nil)
		m55Channels(e)
		m55Grants(t, e, e.root, map[string]bool{"references": true, "public_pages": true}).want(t, "setGrantDefaults", http.StatusOK)
		e.only(t, e.jevChain("u1", m55Source("message", m55RefsOn)))
		e.push(m55Mention("看 @ch_a", "ch_a"))
		tr := e.latest(t, 1).Trace
		mat := m55Mat(t, tr)
		if !strings.Contains(mat, `"description":"联系 @ch_b"`) || !strings.Contains(mat, `"links":[{"text":"@ch_b","profile":{"kind":"channel"`) || strings.Contains(mat, "@ch_c") && !strings.Contains(mat, `"description":"更多 @ch_c"`) {
			t.Fatalf("material %s", mat)
		}
		if strings.Contains(mat, `"text":"@ch_c"`) || m55LookupCalls(e, "ch_c") != 0 {
			t.Fatalf("second layer followed: %s", mat)
		}
		for _, name := range []string{"ch_a", "ch_b"} {
			if u, ok := m55Use(tr, "reference", name); !ok || u.Status != records.StatusOK || u.Source != records.SourceFetched {
				t.Fatalf("%s %+v", name, tr.Profiles)
			}
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US1/budget", func(t *testing.T) {
		e, seen := m55Start(t, -1005552, nil)
		m55Grants(t, e, e.root, map[string]bool{"references": true, "public_pages": true}).want(t, "setGrantDefaults", http.StatusOK)
		e.only(t, e.jevChain("u1", m55Source("message", m55RefsOn)))
		var names []string
		for i := 1; i <= 16; i++ {
			names = append(names, fmt.Sprintf("ta%03d", i))
		}
		e.push(m55Mention("@"+strings.Join(names, " @"), names...))
		tr := e.latest(t, 1).Trace
		pages := 0
		for _, n := range names {
			pages += e.TME.Requests("/" + n)
		}
		if got := m55LookupCalls(e, "") + pages; got != 12 {
			t.Fatalf("lookups %d (pages %d)", got, pages)
		}
		over := 0
		for _, u := range tr.Profiles {
			if u.Status == records.StatusOverBudget {
				over++
				if u.Source != "" {
					t.Fatalf("over budget source %+v", u)
				}
			}
		}
		if over == 0 || !strings.Contains(m55Mat(t, tr), `"profile":null`) {
			t.Fatalf("profiles %+v", tr.Profiles)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US1/two_blueprints", func(t *testing.T) {
		e, seen := m55Start(t, -1005553, nil)
		m55Channels(e)
		m55Grants(t, e, e.root, map[string]bool{"references": true}).want(t, "setGrantDefaults", http.StatusOK)
		e.only(t, e.jevChain("a", m55Source("message", map[string]bool{"references": true})))
		e.create(t, e.jevChain("b", m55Source("message", map[string]bool{"references": true})))
		e.push(m55Mention("看 @ch_a", "ch_a"))
		rs := e.WaitRecords(t, e.gid, 2, plWait)
		if m55LookupCalls(e, "ch_a") != 1 {
			t.Fatalf("getChat @ch_a %d", m55LookupCalls(e, "ch_a"))
		}
		sources := map[string]int{}
		for _, r := range rs {
			tr := e.detail(t, e.owner, r.ID).Trace
			u, ok := m55Use(tr, "reference", "ch_a")
			if !ok || !strings.Contains(m55Mat(t, tr), `"description":"联系 @ch_b"`) {
				t.Fatalf("trace %+v", tr.Profiles)
			}
			sources[u.Source]++
		}
		if sources[records.SourceFetched] != 1 || sources[records.SourceTask] != 1 {
			t.Fatalf("sources %v", sources)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US1/public_pages", func(t *testing.T) {
		e, seen := m55Start(t, -1005554, nil)
		e.TME.SetPage("/+AbCdEf12", faketme.Invite)
		m55Grants(t, e, e.root, map[string]bool{"references": true, "public_pages": true}).want(t, "setGrantDefaults", http.StatusOK)
		e.only(t, e.jevChain("u1", m55Source("message", m55RefsOn)))
		e.push(models.Message{Text: "进群 https://t.me/+AbCdEf12 和 https://t.me/+Gone5678"})
		tr := e.latest(t, 1).Trace
		mat := m55Mat(t, tr)
		if !strings.Contains(mat, faketme.Invite.Title) || !strings.Contains(mat, "专注搬砖5年老平台") {
			t.Fatalf("material %s", mat)
		}
		if u, ok := m55Use(tr, "reference", "invite:AbCdEf12"); !ok || u.Status != records.StatusUnsupported || u.Source != "" {
			t.Fatalf("invite %+v", tr.Profiles)
		}
		if u, ok := m55Use(tr, "public_page", "https://t.me/+AbCdEf12"); !ok || u.Status != records.StatusOK || u.Source != records.SourceFetched {
			t.Fatalf("page %+v", tr.Profiles)
		}
		e.push(models.Message{Text: "再来 https://t.me/+AbCdEf12 https://t.me/+Gone5678"})
		tr = e.latest(t, 2).Trace
		if u, ok := m55Use(tr, "public_page", "https://t.me/+AbCdEf12"); !ok || u.Source != records.SourceCache {
			t.Fatalf("page %+v", tr.Profiles)
		}
		if n := e.TME.Requests("/+AbCdEf12"); n != 1 {
			t.Fatalf("page requests %d", n)
		}
		if n := e.TME.Requests("/+Gone5678"); n != 2 {
			t.Fatalf("missing page requests %d", n)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US1/pages_without_references", func(t *testing.T) {
		e, seen := m55Start(t, -1005555, nil)
		m55Grants(t, e, e.root, map[string]bool{"references": true, "public_pages": true}).want(t, "setGrantDefaults", http.StatusOK)
		g := e.jevChain("u1", m55Source("message", map[string]bool{"public_pages": true}))
		ws := m55Check(t, e, g)
		found := false
		for _, w := range ws {
			found = found || w.Code == "public_pages_inactive" && w.Location == "nodes/src/config/public_pages"
		}
		if !found {
			t.Fatalf("warnings %+v", ws)
		}
		e.only(t, g)
		m55NoToken(t, e, seen)
	})

	t.Run("US1/all_off_baseline", func(t *testing.T) {
		const chat = int64(-1005556)
		e, seen := m55Start(t, chat, nil)
		m55Grants(t, e, e.root, map[string]bool{"references": true, "public_pages": true, "images": true, "personal_channel": true}).want(t, "setGrantDefaults", http.StatusOK)
		e.TG.SetUserBio(plMemberID, "I like coins")
		oa, oaPreset := e.platform(t, "OpenAI", fakellm.ProtocolOpenAI, e.up.OpenAIURL(), "m-a")
		an, anPreset := e.platform(t, "Anthropic", fakellm.ProtocolAnthropic, e.up.AnthropicURL(), "claude-x")
		g := graph2([]any{plSource(false, true, true),
			m55Decision("dj", e.jev, e.jevPreset, 0),
			m55Decision("do", oa, oaPreset, 160),
			m55Decision("da", an, anPreset, 320),
			plRecord("基线"),
		}, []any{edge("e1", "src", "dj"), edge("e2", "dj", "do"), edge("e3", "do", "da"), edge("e4", "da", "r1")})
		e.only(t, g)
		e.push(m55BaselineMessage(chat))
		e.WaitRecords(t, e.gid, 1, plWait)
		e.WaitIdle(t)
		for _, p := range []string{"jev", "openai", "anthropic"} {
			m55Golden(t, e, p)
		}
		if m55LookupCalls(e, "") != 0 {
			t.Fatal("looked up usernames with everything off")
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US1/member_join", func(t *testing.T) {
		const chat = int64(-1005557)
		e, seen := m55Start(t, chat, nil)
		e.TG.SetBotAdmin(chat, true)
		m55Channels(e)
		m55Grants(t, e, e.root, map[string]bool{"references": true}).want(t, "setGrantDefaults", http.StatusOK)
		d := plJevDecision("d1", "广告号", e.jev, e.jevPreset, "是否像广告号")
		d["config"].(map[string]any)["blocks"] = []string{"member", "join"}
		e.msEnableJoin(t, plGraph(m55Source("member_join", map[string]bool{"references": true, "sender_profile": true}), d, plRecord("j")))
		e.TG.SetUserBio(201, "来看 @ch_a")
		e.TG.JoinMember(chat, 201, faketg.JoinOptions{})
		tr := e.latest(t, 1).Trace
		var mat struct {
			Member struct {
				Links []struct {
					Text    string          `json:"text"`
					Profile json.RawMessage `json:"profile"`
				} `json:"links"`
			} `json:"member"`
		}
		mustJSON(t, []byte(m55Mat(t, tr)), &mat)
		if len(mat.Member.Links) != 1 || mat.Member.Links[0].Text != "@ch_a" || !bytes.Contains(mat.Member.Links[0].Profile, []byte("联系 @ch_b")) {
			t.Fatalf("material %s", m55Mat(t, tr))
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US1/not_granted", func(t *testing.T) {
		e, seen := m55Start(t, -1005558, nil)
		m55Channels(e)
		e.only(t, e.jevChain("u1", m55Source("message", m55RefsOn)))
		e.push(m55Mention("看 @ch_a", "ch_a"))
		tr := e.latest(t, 1).Trace
		if n := m55LookupCalls(e, ""); n != 0 || strings.Contains(m55Mat(t, tr), `"profile"`) {
			t.Fatalf("lookups %d material %s", n, m55Mat(t, tr))
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US1/slow_page", func(t *testing.T) {
		release := make(chan struct{})
		t.Cleanup(func() { close(release) })
		e, seen := m55Start(t, -1005559, func(o *testutil.AppOptions) {
			o.TuneEnrich = func(eo *enrich.Options) {
				eo.Budget = enrich.Budget{Lookups: 8, Window: 10 * time.Second, PerLookup: 300 * time.Millisecond, Images: 10 * time.Second}
			}
		})
		e.TME.SetSlow("/+Slow1234", release)
		m55Grants(t, e, e.root, map[string]bool{"references": true, "public_pages": true}).want(t, "setGrantDefaults", http.StatusOK)
		e.only(t, e.jevChain("u1", m55Source("message", m55RefsOn)))
		e.push(models.Message{Text: "https://t.me/+Slow1234"})
		tr := e.latest(t, 1).Trace
		if u, ok := m55Use(tr, "public_page", "https://t.me/+Slow1234"); !ok || u.Status != records.StatusFailed {
			t.Fatalf("page %+v", tr.Profiles)
		}
		e.push(models.Message{Text: "https://t.me/+Slow1234 again"})
		e.latest(t, 2)
		if n := e.TME.Requests("/+Slow1234"); n != 2 {
			t.Fatalf("slow page requests %d", n)
		}
		m55NoToken(t, e, seen)
	})

	m55US2(t)
	m55US3(t)
	m55US5(t)
	m55US6(t)
	m55US7(t)
}
