//go:build integration

package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/records"
)

type gkvLimitJSON struct {
	Value  int  `json:"value"`
	Custom bool `json:"custom"`
}

type gkvLimitsJSON struct {
	ItemLimit gkvLimitJSON `json:"item_limit"`
	Rate      gkvLimitJSON `json:"rate"`
	Burst     gkvLimitJSON `json:"burst"`
	Disabled  bool         `json:"disabled"`
	Used      int64        `json:"used"`
}

func (e *gkvEnv) gkvRootLimits(t *testing.T, gid int64) gkvLimitsJSON {
	t.Helper()
	r := e.gkvHTTP(t, e.root, http.MethodGet, "/api/root/groups/"+gcIDs(gid)+"/kv", nil)
	r.want(t, "getGroupKVLimits", http.StatusOK)
	var l gkvLimitsJSON
	mustJSON(t, r.body, &l)
	return l
}

func (e *gkvEnv) gkvSetRootLimits(t *testing.T, gid int64, body map[string]any) gkvResp {
	t.Helper()
	r := e.gkvHTTP(t, e.root, http.MethodPut, "/api/root/groups/"+gcIDs(gid)+"/kv", body)
	e.clk.Add(time.Second)
	return r
}

func (e *gkvEnv) gkvRootRow(t *testing.T, gid int64) map[string]json.RawMessage {
	t.Helper()
	r := e.gkvHTTP(t, e.root, http.MethodGet, "/api/root/groups?limit=100", nil)
	r.want(t, "listAllGroups", http.StatusOK)
	var page struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	mustJSON(t, r.body, &page)
	for _, it := range page.Items {
		var id int64
		mustJSON(t, it["id"], &id)
		if id == gid {
			return it
		}
	}
	t.Fatalf("group %d not in the root list", gid)
	return nil
}

type gkvRootKVJSON struct {
	Used     int64 `json:"used"`
	Limit    int   `json:"limit"`
	Busy24h  int64 `json:"busy_24h"`
	Disabled bool  `json:"disabled"`
}

func (e *gkvEnv) gkvRootKV(t *testing.T, gid int64) gkvRootKVJSON {
	t.Helper()
	var v gkvRootKVJSON
	mustJSON(t, e.gkvRootRow(t, gid)["kv"], &v)
	return v
}

func TestGroupKVUS6(t *testing.T) {
	e := gkvStart(t, -100981)
	dee := gkvUser(42, "Dee")
	chatB := int64(-100982)
	gidB := e.addGroup(t, chatB, models.ChatTypeSupergroup, plainUserID)
	ctx := context.Background()
	null := map[string]any{"item_limit": nil, "rate": nil, "burst": nil, "disabled": false}

	t.Run("7 and http-ui 3 the owner cannot reach the Root operations", func(t *testing.T) {
		for _, c := range []struct {
			method, path string
			body         any
		}{
			{http.MethodGet, "/api/root/group-kv-settings", nil},
			{http.MethodPut, "/api/root/group-kv-settings", map[string]any{"item_limit": 1, "rate": 1, "burst": 1}},
			{http.MethodGet, "/api/root/groups/" + gcIDs(e.gid) + "/kv", nil},
			{http.MethodPut, "/api/root/groups/" + gcIDs(e.gid) + "/kv", map[string]any{"item_limit": 1, "rate": nil, "burst": nil, "disabled": true}},
		} {
			for _, c2 := range []*http.Client{e.owner, e.admin} {
				e.gkvHTTP(t, c2, c.method, c.path, c.body).want(t, c.method+" "+c.path, http.StatusNotFound)
			}
		}
		if eff, err := e.GroupKV.Effective(ctx, e.gid); err != nil || eff.ItemLimit != 2000 || eff.Disabled {
			t.Fatalf("owner changed the settings %+v %v", eff, err)
		}
	})

	t.Run("1 and 2 and http-ui 15 defaults, per group, unlimited, back to default", func(t *testing.T) {
		r := e.gkvHTTP(t, e.root, http.MethodGet, "/api/root/group-kv-settings", nil)
		r.want(t, "getGroupKVSettings", http.StatusOK)
		var s map[string]int
		mustJSON(t, r.body, &s)
		if s["item_limit"] != 2000 || s["rate"] != 10 || s["burst"] != 30 {
			t.Fatalf("defaults %v", s)
		}
		r = e.gkvHTTP(t, e.root, http.MethodPut, "/api/root/group-kv-settings", map[string]any{"item_limit": 3000, "rate": 12, "burst": 40})
		r.want(t, "setGroupKVSettings", http.StatusOK)
		e.clk.Add(time.Second)
		for _, gid := range []int64{e.gid, gidB} {
			if l := e.gkvRootLimits(t, gid); l.ItemLimit != (gkvLimitJSON{3000, false}) || l.Rate != (gkvLimitJSON{12, false}) || l.Burst != (gkvLimitJSON{40, false}) {
				t.Fatalf("group %d after new defaults %+v", gid, l)
			}
		}
		if st := e.gkvStatus(t, e.owner, e.gid); st.Limit != 3000 {
			t.Fatalf("group page limit %+v", st)
		}

		r = e.gkvSetRootLimits(t, e.gid, map[string]any{"item_limit": 5000, "rate": 20, "burst": 60, "disabled": false})
		r.want(t, "setGroupKVLimits", http.StatusOK)
		var l gkvLimitsJSON
		mustJSON(t, r.body, &l)
		if l.ItemLimit != (gkvLimitJSON{5000, true}) || l.Rate != (gkvLimitJSON{20, true}) || l.Burst != (gkvLimitJSON{60, true}) {
			t.Fatalf("group A %+v", l)
		}
		if eff, err := e.GroupKV.Cached(ctx, e.gid); err != nil || eff.ItemLimit != 5000 || eff.Rate != 20 || eff.Burst != 60 {
			t.Fatalf("group A effective %+v %v", eff, err)
		}
		if l := e.gkvRootLimits(t, gidB); l.ItemLimit.Value != 3000 || l.Rate.Value != 12 || l.ItemLimit.Custom {
			t.Fatalf("group B changed %+v", l)
		}

		e.gkvSetRootLimits(t, e.gid, map[string]any{"item_limit": -1, "rate": -1, "burst": -1, "disabled": false}).want(t, "unlimited", http.StatusOK)
		if st := e.gkvStatus(t, e.owner, e.gid); st.Limit != -1 || st.Full {
			t.Fatalf("unlimited status %+v", st)
		}
		e.only(t, gkvChain("kv_write", "INCR free", false))
		e.gkvRun(t, dee, 1)
		if issued, _ := e.gkvTurn(t, e.gid); issued != 0 {
			t.Fatalf("unlimited group took %d turns", issued)
		}

		e.gkvSetRootLimits(t, e.gid, null).want(t, "back to default", http.StatusOK)
		if l := e.gkvRootLimits(t, e.gid); l.ItemLimit != (gkvLimitJSON{3000, false}) || l.Rate != (gkvLimitJSON{12, false}) {
			t.Fatalf("back to default %+v", l)
		}

		e.gkvSetRootLimits(t, e.gid, map[string]any{"item_limit": nil, "rate": 20, "burst": nil, "disabled": false}).wantField(t, "rate without burst", "body.rate", groupkv.CodeRateBurstMismatch)
		e.gkvSetRootLimits(t, e.gid, map[string]any{"item_limit": 0, "rate": nil, "burst": nil, "disabled": false}).wantField(t, "item_limit 0", "body.item_limit", groupkv.CodeOutOfRange)
		e.gkvHTTP(t, e.root, http.MethodPut, "/api/root/group-kv-settings", map[string]any{"item_limit": 2000, "rate": -1, "burst": 30}).
			wantField(t, "default rate unlimited alone", "body.rate", groupkv.CodeRateBurstMismatch)
		e.gkvHTTP(t, e.root, http.MethodPut, "/api/root/group-kv-settings", map[string]any{"item_limit": 2000, "rate": 10, "burst": 30}).want(t, "restore defaults", http.StatusOK)
		e.gkvHTTP(t, e.root, http.MethodGet, "/api/root/groups/999999999/kv", nil).want(t, "no such group", http.StatusNotFound)
		e.gkvSetRootLimits(t, 999999999, null).want(t, "set no such group", http.StatusNotFound)
		e.clk.Add(time.Second)
	})

	t.Run("3 and 4 and http-ui 16 switched off, then on again", func(t *testing.T) {
		e.gkvResetRate(t, e.gid)
		e.gkvMust(t, e.gid, "SET keep 1", true)
		e.gkvMust(t, e.gid, "SET drop 1", true)
		e.gkvSetRootLimits(t, e.gid, map[string]any{"item_limit": nil, "rate": nil, "burst": nil, "disabled": true}).want(t, "switch off", http.StatusOK)

		e.seq++
		d := e.bpCreate(t, e.owner, "gkv-off")
		r := e.bpSave(t, e.owner, d.ID, 1, gkvChain("kv_write", "INCR keep", false))
		r.want(t, "save while off", http.StatusCreated)
		var sv bpSavedJSON
		mustJSON(t, r.body, &sv)
		found := false
		for _, w := range sv.Warnings {
			found = found || w.Code == "group_kv_disabled"
		}
		if !found {
			t.Fatalf("warnings %+v", sv.Warnings)
		}
		e.setEnabled(t, d.ID, true)
		for _, old := range e.active {
			e.setEnabled(t, old, false)
		}
		e.active = []int64{d.ID}
		e.gkvReset(t, e.gid)
		tr := e.gkvFail(t, d.ID, dee)
		st := gkvStep(t, tr, "k")
		if st.Status != records.StatusFailed || st.Error == nil || *st.Error != (records.StepError{Category: "group_kv", Reason: groupkv.ReasonDisabled}) {
			t.Fatalf("step while off %+v", st)
		}
		if issued, _ := e.gkvTurn(t, e.gid); issued != 0 {
			t.Fatalf("queued while off: %d", issued)
		}

		if s := e.gkvStatus(t, e.owner, e.gid); !s.Disabled {
			t.Fatalf("status %+v", s)
		}
		if p := e.gkvEntries(t, e.owner, e.gid, nil); p.Total < 2 {
			t.Fatalf("entries while off %+v", p)
		}
		if out := e.gkvMustEdit(t, e.owner, e.gid, map[string]any{"op": "delete", "name": "drop"}); out.Result.Value != 1.0 || !out.Status.Disabled {
			t.Fatalf("delete while off %+v", out)
		}

		e.gkvSetRootLimits(t, e.gid, null).want(t, "switch on", http.StatusOK)
		d2 := e.gkvRun(t, dee, 1)[0]
		if v := gkvStep(t, d2.Trace, "k").KV.Result.Value; v != 2.0 {
			t.Fatalf("INCR keep after switching on = %v", v)
		}
	})

	t.Run("5 and http-ui 17 the Root list and busy failures", func(t *testing.T) {
		e.gkvResetRate(t, e.gid)
		r, _ := e.gkvClear(t, e.owner, e.gid)
		r.want(t, "clear A", http.StatusOK)
		e.gkvMust(t, e.gid, "SET a 1", true)
		e.gkvMust(t, e.gid, "SADD s x", true)
		e.gkvMust(t, e.gid, "SADD s y", true)
		e.gkvMust(t, e.gid, "SET gone 1 EX 5", true)
		e.gkvMust(t, gidB, "SET b 1", true)
		if _, err := e.GroupKV.Edit(ctx, gidB, groupkv.Edit{Op: groupkv.OpSetString, Name: "c", Value: new(string)}); err != nil {
			t.Fatal(err)
		}
		e.gkvSetRootLimits(t, gidB, map[string]any{"item_limit": 10, "rate": nil, "burst": nil, "disabled": true}).want(t, "group B", http.StatusOK)
		bp := e.active[0]
		for range 3 {
			if err := e.GroupKV.MarkBusy(ctx, bp, e.gid, "k", "KV", e.clk.Now()); err != nil {
				t.Fatal(err)
			}
		}
		e.clk.Add(10 * time.Second)

		if got := e.gkvRootKV(t, e.gid); got != (gkvRootKVJSON{Used: 3, Limit: 2000, Busy24h: 3}) {
			t.Fatalf("group A row %+v", got)
		}
		if got := e.gkvRootKV(t, gidB); got != (gkvRootKVJSON{Used: 2, Limit: 10, Disabled: true}) {
			t.Fatalf("group B row %+v", got)
		}
		if l := e.gkvRootLimits(t, e.gid); l.Used != 3 {
			t.Fatalf("limits used %+v", l)
		}

		r = e.gkvHTTP(t, e.owner, http.MethodGet, gkvAPI(e.gid, "/kv-busy-failures", nil), nil)
		r.want(t, "listGroupKVBusyFailures", http.StatusOK)
		var bf struct {
			Items []struct {
				BlueprintID   int64  `json:"blueprint_id"`
				BlueprintName string `json:"blueprint_name"`
				NodeID        string `json:"node_id"`
				NodeName      string `json:"node_name"`
			} `json:"items"`
		}
		mustJSON(t, r.body, &bf)
		if len(bf.Items) != 1 || bf.Items[0].BlueprintID != bp || bf.Items[0].BlueprintName != "gkv-off" || bf.Items[0].NodeID != "k" {
			t.Fatalf("busy failures %s", r.body)
		}

		if err := e.Valkey.Set(ctx, kv.GroupKVBusyKey(e.gid, e.clk.Now()), "x", time.Hour).Err(); err != nil {
			t.Fatal(err)
		}
		if got := e.gkvRootKV(t, e.gid); got.Busy24h != 0 || got.Used != 3 {
			t.Fatalf("unreadable busy counts %+v", got)
		}
	})
}
