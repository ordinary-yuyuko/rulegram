package groupkv

import (
	"context"
	"testing"
	"time"
)

func (r *svcRig) dry(o *Overlay, gid int64, line string) Result {
	r.t.Helper()
	res, err := r.s.ExecOverlay(context.Background(), o, request(r.t, gid, line))
	if err != nil {
		r.t.Fatalf("dry %q: %v", line, err)
	}
	return res
}

func (r *svcRig) dryValue(o *Overlay, gid int64, line string) any {
	r.t.Helper()
	return r.dry(o, gid, line).Fields["value"]
}

func (r *svcRig) unchanged(gid int64, want Dump, items int64) {
	r.t.Helper()
	equalDumps(r.t, dumpOf(r.t, r.s, gid), want)
	if got := r.statsItems(gid); got != items {
		r.t.Errorf("stats items %d, want %d", got, items)
	}
}

func TestOverlayReadsOwnWrites(t *testing.T) {
	r := newSvcRig(t)
	gid := r.group(-1)
	r.ok(gid, "SADD s x")
	r.ok(gid, "SET d v")
	r.ok(gid, "SET warn:42 2")
	before, items := dumpOf(t, r.s, gid), r.statsItems(gid)

	o := NewOverlay()
	if v := r.dryValue(o, gid, "INCR warn:42"); v != int64(3) {
		t.Errorf("INCR %v", v)
	}
	if v := r.dryValue(o, gid, "INCR warn:42"); v != int64(4) {
		t.Errorf("second INCR %v", v)
	}
	r.dry(o, gid, "SET k 1")
	if res := r.dry(o, gid, "GET k"); res.Fields["exists"] != true || res.Fields["value"] != "1" || res.Fields["number"] != int64(1) {
		t.Errorf("GET k %+v", res)
	}
	if v := r.dryValue(o, gid, "SADD s a"); v != int64(1) {
		t.Errorf("SADD %v", v)
	}
	if v := r.dryValue(o, gid, "SCARD s"); v != int64(2) {
		t.Errorf("SCARD %v", v)
	}
	if v := r.dryValue(o, gid, "SISMEMBER s x"); v != true {
		t.Error("db member lost")
	}
	if v := r.dryValue(o, gid, "DEL d"); v != int64(1) {
		t.Errorf("DEL %v", v)
	}
	if v := r.dryValue(o, gid, "EXISTS d"); v != false {
		t.Error("deleted key still exists")
	}
	r.unchanged(gid, before, items)

	if v := r.value(gid, "EXISTS k"); v != false {
		t.Error("k written")
	}
	if v := r.value(gid, "SCARD s"); v != int64(1) {
		t.Errorf("db SCARD %v", v)
	}
	if v := r.dryValue(NewOverlay(), gid, "INCR warn:42"); v != int64(3) {
		t.Errorf("fresh overlay INCR %v", v)
	}
}

func TestOverlayMembers(t *testing.T) {
	r := newSvcRig(t)
	gid := r.group(-1)
	r.ok(gid, "HSET h f1 a")
	r.ok(gid, "HSET h f2 b")
	r.ok(gid, "SADD s x")
	r.ok(gid, "SADD s y")
	before, items := dumpOf(t, r.s, gid), r.statsItems(gid)

	t.Run("on top of db key", func(t *testing.T) {
		o := NewOverlay()
		r.dry(o, gid, "HSET h f1 z")
		r.dry(o, gid, "HDEL h f2")
		r.dry(o, gid, "HSET h f3 c")
		if res := r.dry(o, gid, "HGET h f1"); res.Fields["value"] != "z" {
			t.Errorf("HGET f1 %+v", res)
		}
		if v := r.dryValue(o, gid, "HEXISTS h f2"); v != false {
			t.Error("f2 still there")
		}
		if v := r.dryValue(o, gid, "HLEN h"); v != int64(2) {
			t.Errorf("HLEN %v", v)
		}
		if v := r.dryValue(o, gid, "HINCRBY h f4 5"); v != int64(5) {
			t.Errorf("HINCRBY %v", v)
		}
		if v := r.dryValue(o, gid, "HINCRBY h f4 1"); v != int64(6) {
			t.Errorf("HINCRBY again %v", v)
		}
		r.dry(o, gid, "SREM s x")
		r.dry(o, gid, "SREM s y")
		if v := r.dryValue(o, gid, "EXISTS s"); v != false {
			t.Error("emptied set still exists")
		}
		if v := r.dryValue(o, gid, "SADD s y"); v != int64(1) {
			t.Errorf("SADD after empty %v", v)
		}
		if v := r.dryValue(o, gid, "SISMEMBER s x"); v != false {
			t.Error("old member came back")
		}
	})
	t.Run("whole key replaced", func(t *testing.T) {
		o := NewOverlay()
		r.dry(o, gid, "DEL h")
		r.dry(o, gid, "HSET h f9 q")
		if res := r.dry(o, gid, "HGET h f1"); res.Fields["exists"] != false {
			t.Errorf("old field visible %+v", res)
		}
		if v := r.dryValue(o, gid, "HLEN h"); v != int64(1) {
			t.Errorf("HLEN %v", v)
		}
		r.dry(o, gid, "SET s str")
		if res := r.dry(o, gid, "GET s"); res.Fields["value"] != "str" {
			t.Errorf("GET s %+v", res)
		}
		_, err := r.s.ExecOverlay(context.Background(), o, request(t, gid, "SISMEMBER s x"))
		if checkReason(err) != ReasonWrongType {
			t.Errorf("SISMEMBER on string: %v", err)
		}
	})
	r.unchanged(gid, before, items)
}

func TestOverlayQuota(t *testing.T) {
	r := newSvcRig(t)
	gid := r.group(-1)
	r.limit(gid, 2)
	r.ok(gid, "SET a 1")
	r.ok(gid, "SET b 1")
	before, items := dumpOf(t, r.s, gid), r.statsItems(gid)

	o := NewOverlay()
	if res := r.dry(o, gid, "SET c 1"); !res.Full || res.Fields["full"] != true || res.Fields["ok"] != false {
		t.Errorf("SET c on full %+v", res)
	}
	if res := r.dry(o, gid, "INCR fresh"); !res.Full || res.Fields["value"] != int64(0) {
		t.Errorf("INCR fresh on full %+v", res)
	}
	if res := r.dry(o, gid, "SET a 9"); res.Full || res.Fields["ok"] != true {
		t.Errorf("SET existing %+v", res)
	}
	r.dry(o, gid, "DEL a")
	if res := r.dry(o, gid, "SET c 1"); res.Full || res.Fields["ok"] != true {
		t.Errorf("SET c after DEL %+v", res)
	}
	if res := r.dry(o, gid, "SADD s m"); !res.Full {
		t.Errorf("SADD after refill %+v", res)
	}
	r.unchanged(gid, before, items)

	r.limit(gid, 3)
	o = NewOverlay()
	if res := r.dry(o, gid, "SET c 1"); res.Full {
		t.Errorf("SET c under limit %+v", res)
	}
	if res := r.dry(o, gid, "SET d 1"); !res.Full {
		t.Errorf("overlay net not counted %+v", res)
	}
	r.limit(gid, Unlimited)
	for _, line := range []string{"SET e 1", "SET f 1", "SADD g m"} {
		if res := r.dry(o, gid, line); res.Full {
			t.Errorf("%s unlimited %+v", line, res)
		}
	}
	r.unchanged(gid, before, items)
}

func TestOverlayExpiry(t *testing.T) {
	r := newSvcRig(t)
	gid := r.group(-1)
	r.limit(gid, 1)
	r.ok(gid, "SET old v EX 60")
	r.clk.Add(61 * time.Second)
	before, items := dumpOf(t, r.s, gid), r.statsItems(gid)

	o := NewOverlay()
	if v := r.dryValue(o, gid, "EXISTS old"); v != false {
		t.Error("expired db key visible")
	}
	if v := r.dryValue(o, gid, "SADD old n"); v != int64(1) {
		t.Errorf("SADD over expired %v", v)
	}
	if v := r.dryValue(o, gid, "SCARD old"); v != int64(1) {
		t.Errorf("SCARD over expired %v", v)
	}
	r.dry(o, gid, "DEL old")
	if res := r.dry(o, gid, "SET t v EX 10"); res.Full {
		t.Errorf("SET t %+v", res)
	}
	if res := r.dry(o, gid, "SET u v"); !res.Full {
		t.Errorf("SET u while t lives %+v", res)
	}
	if v := r.dryValue(o, gid, "TTL t"); v != int64(10) {
		t.Errorf("TTL %v", v)
	}
	r.clk.Add(11 * time.Second)
	if v := r.dryValue(o, gid, "EXISTS t"); v != false {
		t.Error("expired overlay key visible")
	}
	if res := r.dry(o, gid, "SET u v"); res.Full {
		t.Errorf("SET u after t expired %+v", res)
	}
	r.unchanged(gid, before, items)
}
