//go:build integration

package app_test

import (
	"context"
	"reflect"
	"strconv"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/records"
)

func gkvDryBranch(command, expr string) map[string]any {
	ns := []any{plSource(false, false, false), gkvNode("k", "kv_write", "kvdb1", command), gkvCond("c", expr),
		plLabels("yes", "yes"), plLabels("no", "no"), gkvSink()}
	es := []any{
		gkvEdge("e1", "src", "out", "k", "in"), gkvEdge("e2", "k", "out", "c", "in"),
		gkvEdge("e3", "c", "yes", "yes", "in"), gkvEdge("e4", "c", "no", "no", "in"),
		gkvEdge("e5", "yes", "out", "r1", "in"), gkvEdge("e6", "no", "out", "r1", "in"),
		gkvEdge("d2", "k", "result", "c", "kvdb1"),
	}
	return map[string]any{"schema": 2, "nodes": ns, "edges": es}
}

func gkvDryPair(write, read string) map[string]any {
	ns := []any{plSource(false, false, false), gkvNode("w", "kv_write", "kvdb1", write), gkvNode("g", "kv_read", "kvdb2", read), gkvSink()}
	es := []any{gkvEdge("e1", "src", "out", "w", "in"), gkvEdge("e2", "w", "out", "g", "in"), gkvEdge("e3", "g", "out", "r1", "in")}
	return map[string]any{"schema": 2, "nodes": ns, "edges": es}
}

func (e *gkvEnv) gkvDry(t *testing.T, bp int64, g map[string]any) records.Trace {
	t.Helper()
	return e.m55Dry(t, e.owner, bp, g, m55FormMsg("hi", ""), nil).ok(t, "dry run")
}

func gkvRan(tr records.Trace, node string) bool {
	for _, s := range tr.Steps {
		if s.NodeID == node {
			return true
		}
	}
	return false
}

type gkvState struct {
	dump groupkv.Dump
	used int64
	turn map[string]string
	busy []string
}

func (e *gkvEnv) gkvState(t *testing.T) gkvState {
	t.Helper()
	ctx := context.Background()
	d, err := e.GroupKV.Dump(ctx, e.gid)
	if err != nil {
		t.Fatal(err)
	}
	st, err := e.GroupKV.Status(ctx, e.gid)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.Valkey.HGetAll(ctx, kv.TurnKey(e.gid)).Result()
	if err != nil {
		t.Fatal(err)
	}
	var busy []string
	for _, p := range []string{"mdm:gkv:busy:" + strconv.FormatInt(e.gid, 10) + ":*", "mdm:bp:kvbusy:*"} {
		ks, err := e.Valkey.Keys(ctx, p).Result()
		if err != nil {
			t.Fatal(err)
		}
		busy = append(busy, ks...)
	}
	return gkvState{dump: d, used: st.Used, turn: turn, busy: busy}
}

func (e *gkvEnv) gkvUnchanged(t *testing.T, want gkvState) {
	t.Helper()
	got := e.gkvState(t)
	if !reflect.DeepEqual(got.dump, want.dump) {
		t.Fatalf("group kv changed: %+v → %+v", want.dump, got.dump)
	}
	if got.used != want.used {
		t.Fatalf("used items %d → %d", want.used, got.used)
	}
	if !reflect.DeepEqual(got.turn, want.turn) {
		t.Fatalf("turn hash %v → %v", want.turn, got.turn)
	}
	if len(got.busy) != 0 {
		t.Fatalf("busy marks %v", got.busy)
	}
}

func (e *gkvEnv) gkvSet(t *testing.T, g groupkv.GroupSettings) {
	t.Helper()
	if err := e.GroupKV.SetGroup(context.Background(), e.gid, g); err != nil {
		t.Fatal(err)
	}
}
