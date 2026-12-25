//go:build integration

package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/records"
)

func TestGroupKVUS5(t *testing.T) {
	e := gkvStart(t, -100955)
	e.gkvMust(t, e.gid, "SET warn:42 2", true)
	bp := e.bpCreate(t, e.owner, "gkv-dry").ID
	incr := gkvDryBranch("INCR warn:42", "kvdb1.value >= 3")

	t.Run("1 INCR then >= 3", func(t *testing.T) {
		before := e.gkvState(t)
		for i := 0; i < 2; i++ {
			tr := e.gkvDry(t, bp, incr)
			st := gkvStep(t, tr, "k")
			if st.KV == nil || !st.KV.DryRun || !st.KV.Write || st.KV.Result == nil || st.KV.Result.Value != 3.0 {
				t.Fatalf("run %d: kv step %+v", i+1, st.KV)
			}
			if !gkvRan(tr, "yes") || gkvRan(tr, "no") {
				t.Fatalf("run %d: wrong branch %+v", i+1, tr.Steps)
			}
			e.gkvUnchanged(t, before)
			if v := e.gkvMust(t, e.gid, "GET warn:42", false).Fields["value"]; v != "2" {
				t.Fatalf("run %d: warn:42 = %v", i+1, v)
			}
		}
	})

	t.Run("2 SET then GET", func(t *testing.T) {
		before := e.gkvState(t)
		tr := e.gkvDry(t, bp, gkvDryPair("SET k 1", "GET k"))
		if w := gkvStep(t, tr, "w").KV; w == nil || !w.DryRun || w.Result == nil || w.Result.OK == nil || !*w.Result.OK {
			t.Fatalf("SET step %+v", w)
		}
		g := gkvStep(t, tr, "g").KV
		if g == nil || g.DryRun || g.Result == nil || g.Result.Value != "1" || g.Result.Exists == nil || !*g.Result.Exists {
			t.Fatalf("GET step %+v", g)
		}
		e.gkvUnchanged(t, before)
		if v := e.gkvMust(t, e.gid, "EXISTS k", false).Fields["value"]; v != false {
			t.Fatal("k written by dry run")
		}
	})

	t.Run("3 full", func(t *testing.T) {
		one := 1
		e.gkvSet(t, groupkv.GroupSettings{ItemLimit: &one})
		defer e.gkvSet(t, groupkv.GroupSettings{})
		before := e.gkvState(t)
		tr := e.gkvDry(t, bp, gkvDryPair("SET other 1", "EXISTS other"))
		if w := gkvStep(t, tr, "w").KV; w == nil || w.Result == nil || !w.Result.Full || w.Result.OK == nil || *w.Result.OK {
			t.Fatalf("SET on full %+v", w)
		}
		if g := gkvStep(t, tr, "g").KV; g.Result.Value != false {
			t.Fatalf("EXISTS after full %+v", g.Result)
		}
		e.gkvUnchanged(t, before)
	})

	t.Run("4 group is queueing", func(t *testing.T) {
		rate, burst := 1, 1
		e.gkvSet(t, groupkv.GroupSettings{Rate: &rate, Burst: &burst})
		defer e.gkvSet(t, groupkv.GroupSettings{})
		kvs := kv.NewStore(e.Valkey)
		for i := 0; i < 2; i++ {
			if _, err := kvs.TakeTurn(context.Background(), e.gid, e.clk.Now(), rate, burst, time.Minute); err != nil {
				t.Fatal(err)
			}
		}
		before := e.gkvState(t)
		if len(before.turn) == 0 {
			t.Fatal("no turn hash")
		}
		tr := e.gkvDry(t, bp, incr)
		st := gkvStep(t, tr, "k")
		if st.Status != records.StatusOK || st.KV == nil || st.KV.WaitedMS != 0 || st.KV.Result == nil || st.KV.Result.Value != 3.0 {
			t.Fatalf("dry INCR while queueing %+v %+v", st, st.KV)
		}
		e.gkvUnchanged(t, before)
	})

	t.Run("disabled", func(t *testing.T) {
		e.gkvSet(t, groupkv.GroupSettings{Disabled: true})
		defer e.gkvSet(t, groupkv.GroupSettings{})
		before := e.gkvState(t)
		tr := e.gkvDry(t, bp, incr)
		st := gkvStep(t, tr, "k")
		if st.Status != records.StatusFailed || st.Error == nil || *st.Error != (records.StepError{Category: "group_kv", Reason: groupkv.ReasonDisabled}) {
			t.Fatalf("disabled step %+v", st)
		}
		e.gkvUnchanged(t, before)
	})

	t.Run("failures leave no busy marks", func(t *testing.T) {
		e.gkvMust(t, e.gid, "SADD set:42 a", true)
		before := e.gkvState(t)
		tr := e.gkvDry(t, bp, gkvDryBranch("INCR set:42", "kvdb1.value >= 3"))
		if st := gkvStep(t, tr, "k"); st.Status != records.StatusFailed || st.Error == nil || st.Error.Reason != groupkv.ReasonWrongType {
			t.Fatalf("wrong type step %+v", st)
		}
		e.gkvUnchanged(t, before)
	})
}
