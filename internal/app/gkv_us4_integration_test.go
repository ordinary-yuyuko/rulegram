//go:build integration

package app_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/store"
)

func gkvNames(es []gkvEntryJSON) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.Name
	}
	return out
}

func TestGroupKVUS4(t *testing.T) {
	e := gkvStart(t, -100971)
	dee := gkvUser(42, "Dee")
	chatB := int64(-100972)
	gidB := e.addGroup(t, chatB, models.ChatTypeSupergroup, plainUserID)

	t.Run("1 and 2 list, view and members", func(t *testing.T) {
		e.gkvResetRate(t, e.gid)
		e.gkvWrite(t, "SET warn:42 2")
		e.gkvWrite(t, "SADD list:a x")
		e.gkvWrite(t, "HSET h:x f1 v1")
		e.gkvMust(t, e.gid, "HSET h:x f2 v2", true)
		e.gkvMust(t, e.gid, "SET warn:7 1 EX 600", true)
		e.gkvMust(t, e.gid, "SET gone v EX 5", true)
		for i := range 100 {
			e.gkvMust(t, e.gid, fmt.Sprintf("SADD big m%03d", i), true)
		}
		start := e.clk.Now()
		e.clk.Add(10 * time.Second)

		if st := e.gkvStatus(t, e.owner, e.gid); st != (gkvStatusJSON{Used: 105, Limit: 2000}) {
			t.Fatalf("status %+v", st)
		}
		p := e.gkvEntries(t, e.admin, e.gid, nil)
		if want := []string{"big", "h:x", "list:a", "warn:42", "warn:7"}; p.Total != 5 || !slices.Equal(gkvNames(p.Items), want) {
			t.Fatalf("entries %v %d", gkvNames(p.Items), p.Total)
		}
		for _, it := range p.Items {
			switch it.Name {
			case "big":
				if it.Type != "set" || it.Items != 100 || it.ExpiresAt != nil {
					t.Fatalf("big %+v", it)
				}
			case "h:x":
				if it.Type != "hash" || it.Items != 2 {
					t.Fatalf("h:x %+v", it)
				}
			case "warn:7":
				if it.Type != "string" || it.Items != 1 || it.ExpiresAt == nil || it.ExpiresAt.Sub(start.Add(600*time.Second)).Abs() > time.Second || it.Value != nil {
					t.Fatalf("warn:7 %+v", it)
				}
			}
		}
		p = e.gkvEntries(t, e.owner, e.gid, url.Values{"prefix": {"warn:"}})
		if p.Total != 2 || !slices.Equal(gkvNames(p.Items), []string{"warn:42", "warn:7"}) {
			t.Fatalf("prefix %v %d", gkvNames(p.Items), p.Total)
		}
		p = e.gkvEntries(t, e.owner, e.gid, url.Values{"page": {"2"}, "limit": {"2"}})
		if p.Total != 5 || !slices.Equal(gkvNames(p.Items), []string{"list:a", "warn:42"}) {
			t.Fatalf("page 2 %v %d", gkvNames(p.Items), p.Total)
		}
		r := e.gkvHTTP(t, e.owner, http.MethodGet, gkvAPI(e.gid, "/kv/entries", url.Values{"limit": {"101"}}), nil)
		r.want(t, "limit 101", http.StatusUnprocessableEntity)

		r, en := e.gkvEntry(t, e.owner, e.gid, "warn:42")
		r.want(t, "getGroupKVEntry", http.StatusOK)
		if en.Type != "string" || en.Value == nil || *en.Value != "2" {
			t.Fatalf("warn:42 %+v", en)
		}
		for _, name := range []string{"gone", "missing"} {
			r, _ = e.gkvEntry(t, e.owner, e.gid, name)
			r.want(t, "entry "+name, http.StatusNotFound)
		}

		seen := map[string]bool{}
		for page := 1; page <= 3; page++ {
			r, mp := e.gkvMembers(t, e.owner, e.gid, url.Values{"name": {"big"}, "page": {strconv.Itoa(page)}, "limit": {"40"}})
			r.want(t, "members", http.StatusOK)
			if mp.Total != 100 {
				t.Fatalf("members total %d", mp.Total)
			}
			for _, m := range mp.Items {
				if m.Value != nil || seen[m.Member] {
					t.Fatalf("member %+v", m)
				}
				seen[m.Member] = true
			}
		}
		if len(seen) != 100 {
			t.Fatalf("members %d", len(seen))
		}
		r, mp := e.gkvMembers(t, e.owner, e.gid, url.Values{"name": {"h:x"}})
		r.want(t, "hash members", http.StatusOK)
		got := map[string]string{}
		for _, m := range mp.Items {
			got[m.Member] = *m.Value
		}
		if mp.Total != 2 || got["f1"] != "v1" || got["f2"] != "v2" {
			t.Fatalf("hash %+v", mp)
		}
		r, _ = e.gkvMembers(t, e.owner, e.gid, url.Values{"name": {"warn:42"}})
		r.wantReason(t, "members of a string", http.StatusConflict, groupkv.ReasonWrongType)
	})

	t.Run("http-ui 7 names with URL characters and Chinese", func(t *testing.T) {
		e.gkvResetRate(t, e.gid)
		for _, name := range []string{"a/b?c#d%e", "警告:甲"} {
			e.gkvMustEdit(t, e.owner, e.gid, map[string]any{"op": "set_string", "name": name, "value": "v1"})
			e.gkvMustEdit(t, e.owner, e.gid, map[string]any{"op": "set_string", "name": name, "value": "v2"})
			if p := e.gkvEntries(t, e.owner, e.gid, url.Values{"prefix": {name}}); p.Total != 1 || p.Items[0].Name != name {
				t.Fatalf("%q list %+v", name, p)
			}
			r, en := e.gkvEntry(t, e.owner, e.gid, name)
			r.want(t, "entry", http.StatusOK)
			if *en.Value != "v2" {
				t.Fatalf("%q %+v", name, en)
			}
			if out := e.gkvMustEdit(t, e.owner, e.gid, map[string]any{"op": "delete", "name": name}); out.Result.Value != 1.0 {
				t.Fatalf("%q delete %+v", name, out.Result)
			}
			r, _ = e.gkvEntry(t, e.owner, e.gid, name)
			r.want(t, "after delete", http.StatusNotFound)
		}
	})

	t.Run("3 deleted key counts from 1", func(t *testing.T) {
		e.gkvResetRate(t, e.gid)
		out := e.gkvMustEdit(t, e.admin, e.gid, map[string]any{"op": "delete", "name": "warn:42"})
		if out.Result.Value != 1.0 || out.Status.Used != 104 {
			t.Fatalf("delete %+v", out)
		}
		e.only(t, gkvChain("kv_write", "INCR warn:{{ src.sender.id }}", true))
		d := e.gkvRun(t, dee, 1)[0]
		if v := gkvStep(t, d.Trace, "k").KV.Result.Value; v != 1.0 {
			t.Fatalf("INCR after delete = %v", v)
		}
	})

	t.Run("5 member added on the page is seen by SISMEMBER", func(t *testing.T) {
		e.gkvResetRate(t, e.gid)
		out := e.gkvMustEdit(t, e.owner, e.gid, map[string]any{"op": "add_member", "name": "list:trusted", "member": "42"})
		if out.Result.Value != 1.0 {
			t.Fatalf("add_member %+v", out.Result)
		}
		e.only(t, gkvChain("kv_read", "SISMEMBER list:trusted {{ src.sender.id }}", true))
		d := e.gkvRun(t, dee, 1)[0]
		if v := gkvStep(t, d.Trace, "k").KV.Result.Value; v != true {
			t.Fatalf("SISMEMBER = %v", v)
		}
	})

	t.Run("8 deleting while hundreds wait", func(t *testing.T) {
		e.gkvResetRate(t, e.gid)
		e.gkvLimits(t, e.gid, gkvRate(1, 1))
		e.gkvFill(t, e.gid, 300)
		issued, served := e.gkvTurn(t, e.gid)
		began := time.Now()
		out := e.gkvMustEdit(t, e.owner, e.gid, map[string]any{"op": "delete", "name": "list:trusted"})
		if out.Result.Value != 1.0 || time.Since(began) > 5*time.Second {
			t.Fatalf("delete %+v after %v", out.Result, time.Since(began))
		}
		if r, _ := e.gkvEntry(t, e.owner, e.gid, "list:trusted"); r.code != http.StatusNotFound {
			t.Fatalf("entry after delete %d", r.code)
		}
		if res := e.gkvMust(t, e.gid, "EXISTS list:trusted", false); res.Fields["value"] != false {
			t.Fatalf("EXISTS %+v", res)
		}
		if i, s := e.gkvTurn(t, e.gid); i != issued || s != served {
			t.Fatalf("turns %d/%d, were %d/%d", i, s, issued, served)
		}
		e.gkvReset(t, e.gid)
		e.gkvLimits(t, e.gid, gkvRate(10, 30))
	})

	t.Run("4 clear", func(t *testing.T) {
		e.gkvResetRate(t, e.gid)
		e.gkvMust(t, gidB, "SET warn:7 1", true)
		e.gkvMust(t, gidB, "SADD big x", true)
		var stored int64
		if err := e.DB.Model(&store.GroupKVKey{}).Select("COALESCE(SUM(items), 0)").Where("group_id = ?", e.gid).Scan(&stored).Error; err != nil {
			t.Fatal(err)
		}
		r, n := e.gkvClear(t, e.owner, e.gid)
		r.want(t, "clearGroupKV", http.StatusOK)
		if n != stored || n == 0 {
			t.Fatalf("deleted %d, stored %d", n, stored)
		}
		if p := e.gkvEntries(t, e.owner, e.gid, nil); p.Total != 0 {
			t.Fatalf("after clear %+v", p)
		}
		if st := e.gkvStatus(t, e.owner, e.gid); st.Used != 0 {
			t.Fatalf("status after clear %+v", st)
		}
		if p := e.gkvEntries(t, e.plain, gidB, nil); p.Total != 2 {
			t.Fatalf("group B %+v", p)
		}
	})

	t.Run("6 full, too large and if_absent", func(t *testing.T) {
		e.gkvResetRate(t, e.gid)
		e.gkvMustEdit(t, e.owner, e.gid, map[string]any{"op": "set_string", "name": "a", "value": "1"})
		e.gkvMustEdit(t, e.owner, e.gid, map[string]any{"op": "set_string", "name": "b", "value": "1"})
		e.gkvLimits(t, e.gid, gkvItems(2))
		r, _ := e.gkvEdit(t, e.owner, e.gid, map[string]any{"op": "set_string", "name": "c", "value": "1"})
		r.wantReason(t, "new key when full", http.StatusConflict, groupkv.ReasonFull)
		if out := e.gkvMustEdit(t, e.owner, e.gid, map[string]any{"op": "set_string", "name": "a", "value": "2"}); !out.Status.Full || out.Status.Used != 2 {
			t.Fatalf("change existing %+v", out)
		}
		r, _ = e.gkvEdit(t, e.owner, e.gid, map[string]any{"op": "set_string", "name": "a", "value": strings.Repeat("x", 4097)})
		r.wantField(t, "4097 bytes", "body.value", "too_large")
		r, _ = e.gkvEdit(t, e.owner, e.gid, map[string]any{"op": "set_string", "name": "a", "value": "3", "if_absent": true})
		r.wantReason(t, "if_absent", http.StatusConflict, groupkv.ReasonExists)
		if _, en := e.gkvEntry(t, e.owner, e.gid, "a"); *en.Value != "2" {
			t.Fatalf("if_absent changed the value %+v", en)
		}
		r, _ = e.gkvEdit(t, e.owner, e.gid, map[string]any{"op": "rename", "name": "a"})
		r.wantField(t, "unknown op", "body.op", "unknown_value")
		r, _ = e.gkvEdit(t, e.owner, e.gid, map[string]any{"op": "set_string", "name": "a b", "value": "1"})
		r.wantField(t, "space in name", "body.name", "invalid_chars")
		e.gkvLimits(t, e.gid, groupkv.GroupSettings{})
	})

	t.Run("7 web rate limits", func(t *testing.T) {
		e.gkvResetRate(t, e.gid)
		for i := range 30 {
			c := e.owner
			if i%2 == 1 {
				c = e.admin
			}
			r, _ := e.gkvEdit(t, c, e.gid, map[string]any{"op": "delete", "name": "nothing"})
			r.want(t, fmt.Sprintf("write %d", i+1), http.StatusOK)
		}
		r, _ := e.gkvEdit(t, e.admin, e.gid, map[string]any{"op": "delete", "name": "nothing"})
		r.wantReason(t, "31st write", http.StatusTooManyRequests, groupkv.ReasonRateLimited)
		if n, err := strconv.Atoi(r.retryAfter); err != nil || n < 1 || n > 60 {
			t.Fatalf("Retry-After %q", r.retryAfter)
		}
		r, _ = e.gkvClear(t, e.owner, e.gid)
		r.wantReason(t, "clear over the limit", http.StatusTooManyRequests, groupkv.ReasonRateLimited)
		for i := range 120 {
			r := e.gkvHTTP(t, e.owner, http.MethodGet, gkvAPI(e.gid, "/kv/entries", nil), nil)
			r.want(t, fmt.Sprintf("view %d", i+1), http.StatusOK)
		}
		r = e.gkvHTTP(t, e.admin, http.MethodGet, gkvAPI(e.gid, "/kv/entry", url.Values{"name": {"a"}}), nil)
		r.wantReason(t, "121st view", http.StatusTooManyRequests, groupkv.ReasonRateLimited)
		if r.retryAfter == "" {
			t.Fatal("121st view without Retry-After")
		}
		for range 150 {
			e.gkvStatus(t, e.owner, e.gid)
		}
		if p := e.gkvEntries(t, e.plain, gidB, nil); p.Total != 2 {
			t.Fatalf("group B limited too %+v", p)
		}
		e.gkvResetRate(t, e.gid)
	})

	t.Run("9 and http-ui 2 outsiders get 404", func(t *testing.T) {
		e.gkvResetRate(t, e.gid)
		calls := []struct {
			method, path string
			body         any
		}{
			{http.MethodGet, "/kv", nil},
			{http.MethodGet, "/kv/entries", nil},
			{http.MethodGet, "/kv/entry?name=a", nil},
			{http.MethodGet, "/kv/members?name=a", nil},
			{http.MethodPost, "/kv/edit", map[string]any{"op": "delete", "name": "a"}},
			{http.MethodPost, "/kv/clear", map[string]any{}},
			{http.MethodGet, "/kv-busy-failures", nil},
		}
		for _, c := range calls {
			for _, who := range []struct {
				name string
				c    *http.Client
				gid  int64
			}{{"owner of B, not an admin of A", e.plain, e.gid}, {"owner of A on B", e.owner, gidB}, {"no such group", e.owner, 999999999}} {
				r := e.gkvHTTP(t, who.c, c.method, gkvAPI(who.gid, c.path, nil), c.body)
				r.want(t, who.name+" "+c.method+" "+c.path, http.StatusNotFound)
			}
		}
		if _, en := e.gkvEntry(t, e.owner, e.gid, "a"); en.Value == nil || *en.Value != "2" {
			t.Fatalf("outsider changed a %+v", en)
		}
	})
}
