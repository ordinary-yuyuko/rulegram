//go:build integration

package app_test

import (
	"maps"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/records"
)

func TestGroupKVUS1(t *testing.T) {
	e := gkvStart(t, -100951)
	dee := gkvUser(42, "Dee")

	t.Run("1 three increments", func(t *testing.T) {
		e.only(t, gkvBranch("kv_write", "INCR warn:{{ src.sender.id }}", "kvdb1.value >= 3"))
		for i, want := range []struct {
			value float64
			label string
		}{{1, "no"}, {2, "no"}, {3, "yes"}} {
			d := e.gkvRun(t, dee, 1)[0]
			st := gkvStep(t, d.Trace, "k")
			if st.KV == nil || st.KV.Result == nil || st.KV.Result.Value != want.value || st.KV.Op != "incr" || !maps.Equal(st.KV.Args, map[string]string{"key": "warn:42", "amount": "1"}) {
				t.Fatalf("run %d: kv step %+v", i+1, st.KV)
			}
			if !slices.Equal(d.Labels, []string{want.label}) {
				t.Fatalf("run %d: labels %v", i+1, d.Labels)
			}
		}
	})

	t.Run("2 groups are separate", func(t *testing.T) {
		chatB := int64(-100952)
		gidB := e.addGroup(t, chatB, models.ChatTypeSupergroup, plainUserID)
		activeA := e.active
		e.gkvAs(gidB, e.plain, chatB, func() {
			e.active = nil
			e.only(t, gkvChain("kv_write", "INCR warn:42", false))
			d := e.gkvRun(t, dee, 1)[0]
			if st := gkvStep(t, d.Trace, "k"); st.KV.Result.Value != 1.0 {
				t.Fatalf("group B: %+v", st.KV.Result)
			}
		})
		e.active = activeA
		if v := e.gkvMust(t, e.gid, "GET warn:42", false).Fields["value"]; v != "3" {
			t.Fatalf("group A warn:42 = %v", v)
		}
	})

	t.Run("3 another blueprint reads the key", func(t *testing.T) {
		e.only(t, gkvChain("kv_write", "SET seen:user:42 1", false))
		second := e.gkvAlso(t, gkvChain("kv_read", "EXISTS seen:user:42", false))
		ds := e.gkvRun(t, dee, 2)
		for _, d := range ds {
			if d.BlueprintID == second {
				if st := gkvStep(t, d.Trace, "k"); st.KV.Result.Value != true {
					t.Fatalf("EXISTS = %+v", st.KV.Result)
				}
				return
			}
		}
		t.Fatalf("no record from blueprint %d", second)
	})

	t.Run("4 survives a restart and an empty valkey", func(t *testing.T) {
		if err := e.Valkey.FlushDB(t.Context()).Err(); err != nil {
			t.Fatal(err)
		}
		fresh := groupkv.New(groupkv.Options{DB: e.DB})
		for line, want := range map[string]string{"GET warn:42": "3", "GET seen:user:42": "1"} {
			res, err := e.gkvExec(t, fresh, e.gid, line, false)
			if err != nil || res.Fields["value"] != want {
				t.Fatalf("%s after restart: %+v %v", line, res, err)
			}
		}
		e.only(t, gkvChain("kv_read", "GET warn:{{ src.sender.id }}", true))
		d := e.gkvRun(t, dee, 1)[0]
		if st := gkvStep(t, d.Trace, "k"); st.KV.Result.Value != "3" || st.KV.Result.Exists == nil || !*st.KV.Result.Exists {
			t.Fatalf("GET after flush %+v", st.KV.Result)
		}
	})

	t.Run("5 two increments at once", func(t *testing.T) {
		e.gkvMust(t, e.gid, "SET race 1", true)
		var wg sync.WaitGroup
		got := make([]int64, 2)
		for i := range got {
			wg.Add(1)
			go func() {
				defer wg.Done()
				res, err := e.gkvExec(t, e.GroupKV, e.gid, "INCR race", true)
				if err != nil {
					t.Errorf("INCR: %v", err)
					return
				}
				got[i] = res.Fields["value"].(int64)
			}()
		}
		wg.Wait()
		slices.Sort(got)
		if !slices.Equal(got, []int64{2, 3}) || e.gkvMust(t, e.gid, "GET race", false).Fields["value"] != "3" {
			t.Fatalf("results %v", got)
		}
	})

	t.Run("6 deleted key reads as missing", func(t *testing.T) {
		e.gkvMustEdit(t, e.owner, e.gid, map[string]any{"op": "delete", "name": "warn:42"})
		e.only(t, gkvChain("kv_read", "GET warn:{{ src.sender.id }}", true))
		d := e.gkvRun(t, dee, 1)[0]
		if r := gkvStep(t, d.Trace, "k").KV.Result; r.Exists == nil || *r.Exists || r.Value != "" {
			t.Fatalf("GET after delete %+v", r)
		}
	})

	t.Run("7 cooldown", func(t *testing.T) {
		e.only(t, gkvChain("kv_write", "SET cd:remind:{{ src.sender.id }} 1 EX 600 NX", true))
		for i, want := range []bool{true, false, true} {
			if i == 2 {
				e.clk.Add(601 * time.Second)
			}
			d := e.gkvRun(t, dee, 1)[0]
			st := gkvStep(t, d.Trace, "k")
			if r := st.KV.Result; r.OK == nil || *r.OK != want || r.Full {
				t.Fatalf("run %d: %+v", i+1, r)
			}
			if !maps.Equal(st.KV.Args, map[string]string{"key": "cd:remind:42", "value": "1", "expires_in": "600"}) {
				t.Fatalf("args %v", st.KV.Args)
			}
		}
	})

	t.Run("8 interpolated value stays data", func(t *testing.T) {
		e.only(t, gkvChain("kv_write", "SET note:{{ src.sender.id }} {{ src.sender.name }}", true))
		d := e.gkvRun(t, gkvUser(42, "x EX 1"), 1)[0]
		if st := gkvStep(t, d.Trace, "k"); !maps.Equal(st.KV.Args, map[string]string{"key": "note:42", "value": "x EX 1"}) {
			t.Fatalf("args %v", st.KV.Args)
		}
		if v := e.gkvMust(t, e.gid, "GET note:42", false).Fields["value"]; v != "x EX 1" {
			t.Fatalf("note:42 = %v", v)
		}
		if ttl := e.gkvMust(t, e.gid, "TTL note:42", false).Fields["value"]; ttl != int64(-1) {
			t.Fatalf("TTL note:42 = %v", ttl)
		}
	})

	t.Run("9 rejected commands", func(t *testing.T) {
		d := e.bpCreate(t, e.owner, "gkv-reject")
		for _, c := range []struct{ kind, op string }{
			{"kv_write", "keys"},
			{"kv_write", "flushall"},
			{"kv_read", "set"},
			{"kv_write", ""},
		} {
			g := gkvChain(c.kind, "GET k", false)
			cfg := g["nodes"].([]any)[1].(map[string]any)["config"].(map[string]any)
			if c.op == "" {
				cfg["command"] = "INCR k"
			} else {
				cfg["op"] = c.op
			}
			e.bpSave(t, e.owner, d.ID, 1, g).wantReason(t, c.op, http.StatusUnprocessableEntity, "")
		}
	})

	t.Run("10 nullable number", func(t *testing.T) {
		id, version := e.only(t, gkvBranch("kv_read", "GET none:{{ src.sender.id }}", "kvdb1.number >= 3"))
		tr := e.gkvFail(t, id, dee)
		st := gkvStep(t, tr, "c")
		if st.Status != records.StatusFailed || st.Error == nil || st.Error.Category != "expression" {
			t.Fatalf("condition step %+v", st)
		}
		e.save(t, id, version, gkvBranch("kv_read", "GET none:{{ src.sender.id }}", "kvdb1.number != nil && kvdb1.number >= 3"))
		d := e.gkvRun(t, dee, 1)[0]
		if !slices.Equal(d.Labels, []string{"no"}) {
			t.Fatalf("labels %v", d.Labels)
		}
	})

	t.Run("11 failures are recorded", func(t *testing.T) {
		e.gkvMust(t, e.gid, "SADD set:42 a", true)
		e.gkvMust(t, e.gid, "SET num:42 abc", true)
		id, version := e.only(t, gkvChain("kv_read", "GET set:{{ src.sender.id }}", true))
		for i, c := range []struct{ kind, line, reason string }{
			{"kv_read", "GET set:{{ src.sender.id }}", groupkv.ReasonWrongType},
			{"kv_write", "INCR num:{{ src.sender.id }}", groupkv.ReasonNotInteger},
		} {
			if i > 0 {
				e.save(t, id, version, gkvChain(c.kind, c.line, true))
				version++
			}
			tr := e.gkvFail(t, id, dee)
			st := gkvStep(t, tr, "k")
			if st.Status != records.StatusFailed || st.Error == nil || *st.Error != (records.StepError{Category: "group_kv", Reason: c.reason}) ||
				st.KV == nil || st.KV.Result != nil || st.KV.Args["key"] != "set:42" && st.KV.Args["key"] != "num:42" {
				t.Fatalf("%s: step %+v kv %+v", c.line, st, st.KV)
			}
			if tr.Outcome != records.OutcomeFailed {
				t.Fatalf("%s: outcome %s", c.line, tr.Outcome)
			}
		}
	})
}
