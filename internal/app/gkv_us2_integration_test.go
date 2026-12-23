//go:build integration

package app_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/rulegram/internal/config"
	"github.com/madousho-ai/rulegram/internal/groupkv"
	"github.com/madousho-ai/rulegram/internal/kv"
	"github.com/madousho-ai/rulegram/internal/records"
	"github.com/madousho-ai/rulegram/internal/runner"
	"github.com/madousho-ai/rulegram/internal/testutil"
)

const gkvFlood = 60 * time.Second

func gkvUS2Start(t *testing.T, chat int64, tune func(*runner.Options)) *gkvEnv {
	t.Helper()
	return gkvStartWith(t, chat, func(o *testutil.AppOptions, clk *gkvClock) {
		configure := o.Configure
		o.Configure = func(c *config.Config) {
			configure(c)
			c.Worker.Concurrency = 1
		}
		o.TuneRunner = func(r *runner.Options) {
			r.Clock = clk.Now
			r.TaskTimeout = 30 * time.Second
			if tune != nil {
				tune(r)
			}
		}
	})
}

func (e *gkvEnv) gkvReset(t *testing.T, gid int64) {
	t.Helper()
	if err := e.Valkey.Del(context.Background(), kv.TurnKey(gid)).Err(); err != nil {
		t.Fatal(err)
	}
}

func (e *gkvEnv) gkvFill(t *testing.T, gid int64, n int) {
	t.Helper()
	st := kv.NewStore(e.Valkey)
	for range n {
		if _, err := st.TakeTurn(context.Background(), gid, e.clk.Now(), 1, 1, time.Hour); err != nil {
			t.Fatal(err)
		}
	}
}

func (e *gkvEnv) gkvBusy(t *testing.T, id int64, before int) records.Trace {
	t.Helper()
	ts := e.waitTraces(t, id, before+1)
	tr := e.trace(t, id, ts[0].ID).Trace
	st := gkvStep(t, tr, "k")
	if st.Status != records.StatusFailed || st.Error == nil || *st.Error != (records.StepError{Category: "group_kv", Reason: groupkv.ReasonBusy}) {
		t.Fatalf("step %+v", st)
	}
	return tr
}

func gkvInts(t *testing.T, e *gkvEnv, gid int64, line string) int64 {
	t.Helper()
	v, _ := e.gkvMust(t, gid, line, false).Fields["value"].(string)
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		t.Fatalf("%s = %q", line, v)
	}
	return n
}

func TestGroupKVUS2(t *testing.T) {
	dee := gkvUser(42, "Dee")

	t.Run("6 too many waiting", func(t *testing.T) {
		e := gkvUS2Start(t, -100961, func(r *runner.Options) { r.KVWaitPerGroup, r.KVWaitTotal = 2, 3 })
		chatB := int64(-100962)
		gidB := e.addGroup(t, chatB, models.ChatTypeSupergroup, plainUserID)
		idA, _ := e.only(t, gkvChain("kv_write", "INCR q", false))
		var idB int64
		e.gkvAs(gidB, e.plain, chatB, func() {
			e.active = nil
			idB, _ = e.only(t, gkvChain("kv_write", "INCR q", false))
		})
		for _, gid := range []int64{e.gid, gidB} {
			e.gkvLimits(t, gid, gkvRate(1, 1))
		}
		for _, gid := range []int64{e.gid, gidB} {
			e.gkvFill(t, gid, 1)
		}
		e.sl.hold()
		e.gkvPush(e.chat, dee, 2)
		e.gkvWaitIssued(t, e.gid, 3)
		e.TG.PushGroupMessage(e.chat, models.Message{Text: "hi", From: dee})
		e.gkvBusy(t, idA, 0)
		e.gkvAs(gidB, e.plain, chatB, func() {
			e.gkvPush(chatB, dee, 1)
			e.gkvWaitIssued(t, gidB, 2)
			e.TG.PushGroupMessage(chatB, models.Message{Text: "hi", From: dee})
			e.gkvBusy(t, idB, 0)
		})
		e.sl.release()
		e.WaitRecords(t, e.gid, 2, plWait)
		e.WaitRecords(t, gidB, 1, plWait)
		e.WaitIdle(t)
		e.gkvFill(t, e.gid, 1)
		issued, _ := e.gkvTurn(t, e.gid)
		e.sl.hold()
		e.gkvPush(e.chat, dee, 2)
		e.gkvWaitIssued(t, e.gid, issued+2)
		e.sl.release()
		e.WaitRecords(t, e.gid, 4, plWait)
		e.WaitIdle(t)
		if len(e.traces(t, idA)) != 1 {
			t.Fatalf("traces %d", len(e.traces(t, idA)))
		}
	})

	e := gkvUS2Start(t, -100963, nil)

	t.Run("1 burst then the rate", func(t *testing.T) {
		e.only(t, gkvChain("kv_write", "INCR hits", false))
		before := e.recordCount(t)
		t0 := e.clk.Now()
		e.sl.hold()
		e.gkvPush(e.chat, dee, 40)
		e.gkvWaitIssued(t, e.gid, 40)
		e.WaitRecords(t, e.gid, before+30, plWait)
		e.sl.release()
		rs := e.WaitRecords(t, e.gid, before+40, plWait)
		e.WaitIdle(t)
		var free, waited int
		for _, d := range e.gkvDetails(t, e.gid, e.owner, rs[before:]) {
			st := gkvStep(t, d.Trace, "k")
			if st.KV.WaitedMS == 0 {
				free++
			} else {
				waited++
			}
		}
		if free != 30 || waited != 10 {
			t.Fatalf("free %d waited %d", free, waited)
		}
		if n := gkvInts(t, e, e.gid, "GET hits"); n != 40 {
			t.Fatalf("hits %d", n)
		}
		if d := e.clk.Now().Sub(t0); d < 900*time.Millisecond || d > 1500*time.Millisecond {
			t.Fatalf("took %v", d)
		}
	})

	chatB := int64(-100964)
	gidB := e.addGroup(t, chatB, models.ChatTypeSupergroup, plainUserID)
	e.gkvAs(gidB, e.plain, chatB, func() {
		e.active = nil
		e.only(t, gkvChain("kv_write", "INCR b", false))
	})

	t.Run("2 and 10 a flood does not hold up another group", func(t *testing.T) {
		e.gkvReset(t, e.gid)
		e.gkvLimits(t, e.gid, gkvRate(100, 50))
		e.only(t, gkvChain("kv_write", "INCR flood", false))
		before := e.recordCount(t)
		e.sl.hold()
		e.gkvPush(e.chat, dee, 200)
		e.gkvWaitIssued(t, e.gid, 200)
		e.TG.PushGroupMessage(chatB, models.Message{Text: "hi", From: dee})
		e.WaitRecords(t, gidB, 1, plWait)
		if n := e.recordCount(t); n != before+50 {
			t.Fatalf("group A records %d, want %d", n, before+50)
		}
		e.sl.release()
		e.WaitRecords(t, e.gid, before+200, gkvFlood)
		e.WaitIdle(t)
		if n := gkvInts(t, e, e.gid, "GET flood"); n != 200 {
			t.Fatalf("flood %d", n)
		}
	})

	t.Run("3 first come first served", func(t *testing.T) {
		e.gkvReset(t, e.gid)
		e.gkvLimits(t, e.gid, gkvRate(5, 1))
		g := map[string]any{"schema": 2, "nodes": []any{plSource(false, false, false), gkvNode("k", "kv_write", "kvdb1", "INCR seq"),
			gkvNode("k2", "kv_write", "kvdb2", "HSET order {{ src.sender.id }} {{ kvdb1.value }}"), gkvSink()},
			"edges": []any{gkvEdge("e1", "src", "out", "k", "in"), gkvEdge("e2", "k", "out", "k2", "in"), gkvEdge("e3", "k2", "out", "r1", "in"),
				gkvEdge("d1", "src", "sender", "k2", "src.sender"), gkvEdge("d2", "k", "result", "k2", "kvdb1")}}
		e.only(t, g)
		e.gkvAlso(t, gkvChain("kv_read", "GET seq", false))
		before := e.recordCount(t)
		const n = 10
		e.sl.hold()
		for i := 1; i <= n; i++ {
			issued, _ := e.gkvTurn(t, e.gid)
			e.TG.PushGroupMessage(e.chat, models.Message{Text: "hi", From: gkvUser(int64(100+i), "u")})
			e.gkvWaitIssued(t, e.gid, issued+1)
		}
		e.sl.release()
		e.WaitRecords(t, e.gid, before+2*n, plWait)
		e.WaitIdle(t)
		seen := map[int64]bool{}
		for i := 1; i <= n; i++ {
			seen[gkvInts(t, e, e.gid, "HGET order "+strconv.Itoa(100+i))] = true
		}
		for i := int64(1); i <= n; i++ {
			if !seen[i] {
				t.Fatalf("seq %d missing: %v", i, seen)
			}
		}
		if v := gkvInts(t, e, e.gid, "GET seq"); v != n {
			t.Fatalf("seq %d", v)
		}
	})

	t.Run("4 and 9 busy fails at once and is marked", func(t *testing.T) {
		e.gkvReset(t, e.gid)
		e.gkvLimits(t, e.gid, gkvRate(1, 1))
		e.gkvFill(t, e.gid, 5)
		id, _ := e.only(t, map[string]any{"schema": 2, "nodes": []any{plSource(false, false, false), gkvNodeWait("k", "kv_write", "kvdb1", "INCR warn:{{ src.sender.id }}", 2), gkvSink()},
			"edges": []any{gkvEdge("e1", "src", "out", "k", "in"), gkvEdge("e2", "k", "out", "r1", "in"), gkvEdge("d1", "src", "sender", "k", "src.sender")}})
		cs0, err := e.GroupKV.BusyCounts(context.Background(), []int64{e.gid})
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		e.TG.PushGroupMessage(e.chat, models.Message{Text: "hi", From: dee})
		tr := e.gkvBusy(t, id, 0)
		if d := time.Since(start); d >= time.Second {
			t.Fatalf("failed after %v", d)
		}
		if st := gkvStep(t, tr, "k"); st.KV == nil || len(st.KV.Args) != 1 || st.KV.Args[0] != "warn:42" {
			t.Fatalf("kv %+v", st.KV)
		}
		e.WaitIdle(t)
		fs, err := e.GroupKV.BusyFailures(context.Background(), e.gid)
		if err != nil || len(fs) == 0 || fs[0].BlueprintID != id || fs[0].NodeID != "k" || fs[0].BlueprintName == "" {
			t.Fatalf("busy failures %+v %v", fs, err)
		}
		cs, err := e.GroupKV.BusyCounts(context.Background(), []int64{e.gid, gidB})
		if err != nil || cs[e.gid] != cs0[e.gid]+1 || cs[gidB] != 0 {
			t.Fatalf("busy counts %v %v", cs, err)
		}
	})

	t.Run("5 longer than the task has left", func(t *testing.T) {
		e.gkvReset(t, e.gid)
		e.gkvLimits(t, e.gid, gkvRate(1, 1))
		e.gkvFill(t, e.gid, 45)
		id, _ := e.only(t, map[string]any{"schema": 2, "nodes": []any{plSource(false, false, false), gkvNodeWait("k", "kv_write", "kvdb1", "INCR t", 60), gkvSink()},
			"edges": []any{gkvEdge("e1", "src", "out", "k", "in"), gkvEdge("e2", "k", "out", "r1", "in")}})
		e.TG.PushGroupMessage(e.chat, models.Message{Text: "hi", From: dee})
		e.gkvBusy(t, id, 0)
		e.WaitIdle(t)
	})

	t.Run("7 raising the rate speeds up the queue", func(t *testing.T) {
		e.gkvReset(t, e.gid)
		e.gkvLimits(t, e.gid, gkvRate(1, 1))
		e.only(t, gkvChain("kv_write", "INCR raised", false))
		before := e.recordCount(t)
		t0 := e.clk.Now()
		e.sl.hold()
		e.gkvPush(e.chat, dee, 5)
		e.gkvWaitIssued(t, e.gid, 5)
		if err := e.GroupKV.SetGroup(context.Background(), e.gid, gkvRate(100, 1)); err != nil {
			t.Fatal(err)
		}
		e.sl.release()
		e.WaitRecords(t, e.gid, before+5, plWait)
		e.WaitIdle(t)
		if d := e.clk.Now().Sub(t0); d > time.Second {
			t.Fatalf("took %v", d)
		}
	})

	t.Run("8 unlimited does not queue", func(t *testing.T) {
		e.gkvReset(t, e.gid)
		e.gkvLimits(t, e.gid, gkvRate(groupkv.Unlimited, groupkv.Unlimited))
		e.only(t, gkvChain("kv_write", "INCR free", false))
		before := e.recordCount(t)
		e.gkvPush(e.chat, dee, 40)
		rs := e.WaitRecords(t, e.gid, before+40, plWait)
		e.WaitIdle(t)
		for _, d := range e.gkvDetails(t, e.gid, e.owner, rs[before:]) {
			if st := gkvStep(t, d.Trace, "k"); st.KV.WaitedMS != 0 {
				t.Fatalf("waited %+v", st.KV)
			}
		}
		if n, err := e.Valkey.Exists(context.Background(), kv.TurnKey(e.gid)).Result(); err != nil || n != 0 {
			t.Fatalf("turn key %d %v", n, err)
		}
	})
}
