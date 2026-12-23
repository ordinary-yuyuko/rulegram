package groupkv

import (
	"context"
	"strings"
	"testing"
	"time"
)

type memRig struct {
	t   *testing.T
	m   *memory
	now time.Time
}

func newMemRig(t *testing.T) *memRig {
	return &memRig{t: t, m: newMemory(), now: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)}
}

func (r *memRig) exec(line string) (Result, int64, error) {
	r.t.Helper()
	cmd, issues := Parse(line, true)
	if len(issues) != 0 && firstCode(issues) == CodeWrongNode {
		cmd, issues = Parse(line, false)
	}
	if len(issues) != 0 {
		r.t.Fatalf("%q: %+v", line, issues)
	}
	args := make([][]byte, len(cmd.Args))
	for i, a := range cmd.Args {
		args[i] = []byte(a.Text)
	}
	if err := CheckArgs(cmd, args); err != nil {
		r.t.Fatalf("%q: %v", line, err)
	}
	return r.m.exec(context.Background(), cmd, args, r.now)
}

func (r *memRig) ok(line string) Result {
	r.t.Helper()
	res, _, err := r.exec(line)
	if err != nil {
		r.t.Fatalf("%q: %v", line, err)
	}
	return res
}

func (r *memRig) value(line string) any {
	r.t.Helper()
	return r.ok(line).Fields["value"]
}

func (r *memRig) fail(line, reason string) {
	r.t.Helper()
	_, _, err := r.exec(line)
	if checkReason(err) != reason {
		r.t.Errorf("%q: want %s got %v", line, reason, err)
	}
}

func (r *memRig) items() int64 { return r.m.items(r.now) }

func TestApplyCounters(t *testing.T) {
	r := newMemRig(t)
	for i, want := range []int64{1, 2, 3} {
		if got := r.value(`INCR warn:42`); got != want {
			t.Errorf("INCR %d: %v", i, got)
		}
	}
	if got := r.value(`DECRBY warn:42 5`); got != int64(-2) {
		t.Errorf("DECRBY: %v", got)
	}
	if got := r.value(`INCRBY warn:42 -3`); got != int64(-5) {
		t.Errorf("INCRBY: %v", got)
	}
	if got := r.value(`DECR fresh`); got != int64(-1) {
		t.Errorf("DECR: %v", got)
	}

	r.ok(`SET s abc`)
	r.fail(`INCR s`, ReasonNotInteger)
	for _, v := range []string{`" 1"`, `"+1"`, `1.0`, `007`, `-0`, `""`} {
		r.ok(`SET s ` + v)
		r.fail(`INCR s`, ReasonNotInteger)
	}
	r.ok(`SADD set a`)
	r.fail(`INCR set`, ReasonWrongType)
	r.ok(`HSET h f 1`)
	r.fail(`INCRBY h 1`, ReasonWrongType)

	r.ok(`SET max 9223372036854775807`)
	r.fail(`INCR max`, ReasonOverflow)
	if got := r.ok(`GET max`).Fields["value"]; got != "9223372036854775807" {
		t.Errorf("overflow changed value: %v", got)
	}
	r.fail(`DECRBY zero -9223372036854775808`, ReasonOverflow)
	r.ok(`SET min -9223372036854775808`)
	r.fail(`DECR min`, ReasonOverflow)
	r.fail(`INCRBY min -1`, ReasonOverflow)
	if got := r.value(`INCRBY min 9223372036854775807`); got != int64(-1) {
		t.Errorf("min+max: %v", got)
	}

	r.ok(`SET ttl 5 EX 100`)
	r.ok(`INCR ttl`)
	if got := r.value(`TTL ttl`); got != int64(100) {
		t.Errorf("INCR keeps expiry: %v", got)
	}

	if got := r.value(`HINCRBY hc f 5`); got != int64(5) {
		t.Errorf("HINCRBY new: %v", got)
	}
	if got := r.value(`HINCRBY hc f -7`); got != int64(-2) {
		t.Errorf("HINCRBY: %v", got)
	}
	r.ok(`HSET hc g x`)
	r.fail(`HINCRBY hc g 1`, ReasonNotInteger)
	r.ok(`HSET hc big 9223372036854775807`)
	r.fail(`HINCRBY hc big 1`, ReasonOverflow)
	r.fail(`HINCRBY warn:42 f 1`, ReasonWrongType)
}

func TestApplySet(t *testing.T) {
	r := newMemRig(t)
	for i, want := range []bool{true, false} {
		if got := r.ok(`SET once 1 EX 600 NX`).Fields["ok"]; got != want {
			t.Errorf("NX %d: %v", i, got)
		}
	}
	r.now = r.now.Add(601 * time.Second)
	if got := r.ok(`SET once 1 EX 600 NX`).Fields["ok"]; got != true {
		t.Errorf("NX after expiry: %v", got)
	}
	if got := r.ok(`SET nope 1 XX`).Fields["ok"]; got != false {
		t.Errorf("XX missing: %v", got)
	}
	if got := r.value(`EXISTS nope`); got != false {
		t.Errorf("XX wrote: %v", got)
	}
	if got := r.ok(`SET once 2 XX`).Fields["ok"]; got != true {
		t.Errorf("XX present: %v", got)
	}

	r.ok(`SET a 1 EX 100`)
	r.ok(`SET a 2 KEEPTTL`)
	if got := r.value(`TTL a`); got != int64(100) {
		t.Errorf("KEEPTTL: %v", got)
	}
	r.ok(`SET a 3`)
	if got := r.value(`TTL a`); got != int64(-1) {
		t.Errorf("no KEEPTTL: %v", got)
	}
	r.ok(`SET a 4 PX 1500`)
	if got := r.value(`TTL a`); got != int64(2) {
		t.Errorf("PX: %v", got)
	}

	r.ok(`SADD s x`)
	r.ok(`SADD s y`)
	r.ok(`SADD s z`)
	before := r.items()
	_, net, err := r.exec(`SET s v`)
	if err != nil || net != -2 || r.items() != before-2 {
		t.Errorf("SET over set: net %d items %d->%d %v", net, before, r.items(), err)
	}
	if got := r.ok(`GET s`).Fields["value"]; got != "v" {
		t.Errorf("type changed: %v", got)
	}
	r.fail(`SISMEMBER s x`, ReasonWrongType)
	r.ok(`SADD s2 x`)
	r.ok(`DEL s2`)
	if _, ok := r.m.keys["s2"]; ok {
		t.Errorf("DEL left key")
	}
	r.ok(`SET s x`)
	r.ok(`DEL s`)
	r.ok(`SADD s fresh`)
	if got := r.value(`SCARD s`); got != int64(1) {
		t.Errorf("old members came back: %v", got)
	}

	r.ok(`SET x "x EX 1"`)
	if got := r.ok(`GET x`).Fields["value"]; got != "x EX 1" {
		t.Errorf("value with spaces: %v", got)
	}
	if got := r.value(`TTL x`); got != int64(-1) {
		t.Errorf("value made ttl: %v", got)
	}
}

func TestApplyGetConversions(t *testing.T) {
	r := newMemRig(t)
	for _, tc := range []struct {
		value  string
		number any
		bool   any
	}{
		{`3`, int64(3), nil},
		{`1.5`, 1.5, nil},
		{`-2.25`, -2.25, nil},
		{`-7`, int64(-7), nil},
		{`true`, nil, true},
		{`false`, nil, false},
		{`1`, int64(1), true},
		{`0`, int64(0), false},
		{`abc`, nil, nil},
		{`""`, nil, nil},
		{`" 3"`, nil, nil},
		{`"3 "`, nil, nil},
		{`NaN`, nil, nil},
		{`Inf`, nil, nil},
		{`-Inf`, nil, nil},
		{`0x10`, nil, nil},
		{`1e3`, nil, nil},
		{`+3`, nil, nil},
		{`TRUE`, nil, nil},
		{`.5`, nil, nil},
		{`5.`, nil, nil},
	} {
		r.ok(`SET k ` + tc.value)
		f := r.ok(`GET k`).Fields
		if f["exists"] != true || f["number"] != tc.number || f["bool"] != tc.bool || f["full"] != false {
			t.Errorf("%s: %+v", tc.value, f)
		}
		if f["value"] != strings.Trim(tc.value, `"`) {
			t.Errorf("%s value: %+v", tc.value, f)
		}
	}
	f := r.ok(`GET missing`).Fields
	want := map[string]any{"exists": false, "value": "", "number": nil, "bool": nil, "full": false}
	if len(f) != len(want) {
		t.Errorf("missing fields: %+v", f)
	}
	for k, v := range want {
		if got, ok := f[k]; !ok || got != v {
			t.Errorf("missing %s: %+v", k, f)
		}
	}

	r.ok(`HSET h f 2.5`)
	f = r.ok(`HGET h f`).Fields
	if f["exists"] != true || f["value"] != "2.5" || f["number"] != 2.5 {
		t.Errorf("HGET: %+v", f)
	}
	f = r.ok(`HGET h g`).Fields
	if f["exists"] != false || f["value"] != "" || f["number"] != nil || f["bool"] != nil {
		t.Errorf("HGET missing field: %+v", f)
	}
	r.ok(`SADD s a`)
	r.fail(`GET s`, ReasonWrongType)
	r.fail(`GET h`, ReasonWrongType)
	r.fail(`HGET s a`, ReasonWrongType)
	r.fail(`HGET k a`, ReasonWrongType)
	if got := r.value(`EXISTS s`); got != true {
		t.Errorf("EXISTS any type: %v", got)
	}
}

func TestApplySetsAndHashes(t *testing.T) {
	r := newMemRig(t)
	if a, b := r.value(`SADD s a`), r.value(`SADD s a`); a != int64(1) || b != int64(0) {
		t.Errorf("SADD twice: %v %v", a, b)
	}
	if got := r.value(`SISMEMBER s a`); got != true {
		t.Errorf("SISMEMBER: %v", got)
	}
	if got := r.value(`SISMEMBER s b`); got != false {
		t.Errorf("SISMEMBER other: %v", got)
	}
	if got := r.value(`SREM s b`); got != int64(0) {
		t.Errorf("SREM absent: %v", got)
	}
	if got := r.value(`SREM s a`); got != int64(1) {
		t.Errorf("SREM last: %v", got)
	}
	if got := r.value(`EXISTS s`); got != false {
		t.Errorf("set key left after last member: %v", got)
	}
	if got := r.value(`SREM nope a`); got != int64(0) {
		t.Errorf("SREM missing: %v", got)
	}
	r.ok(`SET str 1`)
	r.fail(`SADD str a`, ReasonWrongType)
	r.fail(`SREM str a`, ReasonWrongType)
	r.fail(`SCARD str`, ReasonWrongType)
	r.fail(`HSET str f v`, ReasonWrongType)
	r.fail(`HLEN str`, ReasonWrongType)
	r.fail(`HEXISTS str f`, ReasonWrongType)
	r.fail(`HDEL str f`, ReasonWrongType)

	if a, b := r.value(`HSET h f 1`), r.value(`HSET h f 2`); a != int64(1) || b != int64(0) {
		t.Errorf("HSET: %v %v", a, b)
	}
	if got := r.ok(`HGET h f`).Fields["value"]; got != "2" {
		t.Errorf("HSET value: %v", got)
	}
	r.ok(`HSET h g 3`)
	if got := r.value(`HLEN h`); got != int64(2) {
		t.Errorf("HLEN: %v", got)
	}
	if got := r.value(`HEXISTS h g`); got != true {
		t.Errorf("HEXISTS: %v", got)
	}
	if got := r.value(`HDEL h x`); got != int64(0) {
		t.Errorf("HDEL absent: %v", got)
	}
	r.ok(`HDEL h f`)
	if got := r.value(`HDEL h g`); got != int64(1) {
		t.Errorf("HDEL last: %v", got)
	}
	if got := r.value(`EXISTS h`); got != false {
		t.Errorf("hash key left after last field: %v", got)
	}
	if got := r.value(`HLEN h`); got != int64(0) {
		t.Errorf("HLEN missing: %v", got)
	}
	if got := r.value(`HDEL h g`); got != int64(0) {
		t.Errorf("HDEL missing: %v", got)
	}
}

func TestApplyExpiry(t *testing.T) {
	r := newMemRig(t)
	r.ok(`SADD s a`)
	r.ok(`SADD s b`)
	before := r.items()
	res, net, err := r.exec(`EXPIRE s 0`)
	if err != nil || res.Fields["value"] != int64(1) || net != -2 || r.items() != before-2 {
		t.Errorf("EXPIRE 0: %+v %d %v", res, net, err)
	}
	if got := r.value(`EXISTS s`); got != false {
		t.Errorf("EXPIRE 0 left key: %v", got)
	}
	r.ok(`SET k v`)
	if got := r.value(`EXPIRE k -5`); got != int64(1) {
		t.Errorf("EXPIRE negative: %v", got)
	}
	if got := r.value(`EXISTS k`); got != false {
		t.Errorf("EXPIRE negative left key: %v", got)
	}
	if got := r.value(`EXPIRE missing 10`); got != int64(0) {
		t.Errorf("EXPIRE missing: %v", got)
	}
	if got := r.value(`EXPIRE missing 0`); got != int64(0) {
		t.Errorf("EXPIRE 0 missing: %v", got)
	}

	r.ok(`SET p v`)
	if got := r.value(`PERSIST p`); got != int64(0) {
		t.Errorf("PERSIST without expiry: %v", got)
	}
	if got := r.value(`PERSIST missing`); got != int64(0) {
		t.Errorf("PERSIST missing: %v", got)
	}
	r.ok(`EXPIRE p 30`)
	if got := r.value(`PERSIST p`); got != int64(1) {
		t.Errorf("PERSIST: %v", got)
	}
	if got := r.value(`TTL p`); got != int64(-1) {
		t.Errorf("PERSIST ttl: %v", got)
	}

	if got := r.value(`TTL missing`); got != int64(-2) {
		t.Errorf("TTL missing: %v", got)
	}
	r.ok(`SET t v EX 600`)
	r.now = r.now.Add(400 * time.Millisecond)
	if got := r.value(`TTL t`); got != int64(600) {
		t.Errorf("TTL 599.6: %v", got)
	}
	r.now = r.now.Add(200 * time.Millisecond)
	if got := r.value(`TTL t`); got != int64(599) {
		t.Errorf("TTL 599.4: %v", got)
	}
	r.ok(`HSET th f v`)
	r.ok(`EXPIRE th 10`)
	if got := r.value(`TTL th`); got != int64(10) {
		t.Errorf("TTL any type: %v", got)
	}

	r.ok(`SET gone 5 EX 10`)
	r.ok(`SADD gs a`)
	r.ok(`SADD gs b`)
	r.ok(`EXPIRE gs 10`)
	live := r.items()
	r.now = r.now.Add(11 * time.Second)
	if r.items() != live-4 {
		t.Errorf("expired still counted: %d -> %d", live, r.items())
	}
	f := r.ok(`GET gone`).Fields
	if f["exists"] != false || f["value"] != "" {
		t.Errorf("GET expired: %+v", f)
	}
	if got := r.value(`EXISTS gone`); got != false {
		t.Errorf("EXISTS expired: %v", got)
	}
	if got := r.value(`TTL gone`); got != int64(-2) {
		t.Errorf("TTL expired: %v", got)
	}
	if got := r.value(`SCARD gs`); got != int64(0) {
		t.Errorf("SCARD expired: %v", got)
	}
	if got := r.value(`SISMEMBER gs a`); got != false {
		t.Errorf("SISMEMBER expired: %v", got)
	}
	if got := r.value(`INCR gone`); got != int64(1) {
		t.Errorf("INCR expired: %v", got)
	}
	if got := r.value(`TTL gone`); got != int64(-1) {
		t.Errorf("INCR on expired inherited expiry: %v", got)
	}
	_, net, _ = r.exec(`SADD gs c`)
	if net != 1 || r.value(`SCARD gs`) != int64(1) {
		t.Errorf("SADD on expired set: net %d", net)
	}
	if got := r.value(`DEL gone2`); got != int64(0) {
		t.Errorf("DEL missing: %v", got)
	}
	r.ok(`SET e v EX 5`)
	r.now = r.now.Add(6 * time.Second)
	if got := r.value(`DEL e`); got != int64(0) {
		t.Errorf("DEL expired: %v", got)
	}
	if got := r.value(`PERSIST e`); got != int64(0) {
		t.Errorf("PERSIST expired: %v", got)
	}
}

func TestApplyNet(t *testing.T) {
	type step struct {
		line string
		net  int64
	}
	for _, tc := range []struct {
		name  string
		steps []step
	}{
		{"set new, overwrite", []step{{`SET k 1`, 1}, {`SET k 2`, 0}, {`SET k 3 NX`, 0}, {`SET n 1 XX`, 0}}},
		{"set over hash", []step{{`HSET h a 1`, 1}, {`HSET h b 1`, 1}, {`SET h v`, -1}}},
		{"del", []step{{`SADD s a`, 1}, {`SADD s b`, 1}, {`DEL s`, -2}, {`DEL s`, 0}}},
		{"incr", []step{{`INCR c`, 1}, {`INCR c`, 0}, {`DECRBY c 3`, 0}}},
		{"expire", []step{{`SET k v`, 1}, {`EXPIRE k 10`, 0}, {`PERSIST k`, 0}, {`EXPIRE k 0`, -1}}},
		{"sets", []step{{`SADD s a`, 1}, {`SADD s a`, 0}, {`SADD s b`, 1}, {`SREM s x`, 0}, {`SREM s a`, -1}, {`SREM s b`, -1}}},
		{"hashes", []step{{`HSET h f 1`, 1}, {`HSET h f 2`, 0}, {`HINCRBY h g 1`, 1}, {`HINCRBY h g 1`, 0}, {`HDEL h f`, -1}, {`HDEL h g`, -1}}},
		{"reads", []step{{`SET k 1`, 1}, {`GET k`, 0}, {`EXISTS k`, 0}, {`TTL k`, 0}}},
	} {
		r := newMemRig(t)
		for _, s := range tc.steps {
			before := r.items()
			_, net, err := r.exec(s.line)
			if err != nil || net != s.net || r.items()-before != s.net {
				t.Errorf("%s %q: net %d items %d->%d %v", tc.name, s.line, net, before, r.items(), err)
			}
		}
	}
}

func TestFullResult(t *testing.T) {
	for _, tc := range []struct {
		line string
		want map[string]any
	}{
		{`INCR k`, map[string]any{"value": int64(0), "full": true}},
		{`HINCRBY h f 1`, map[string]any{"value": int64(0), "full": true}},
		{`SET k v`, map[string]any{"ok": false, "full": true}},
		{`SADD s a`, map[string]any{"value": int64(0), "full": true}},
		{`HSET h f v`, map[string]any{"value": int64(0), "full": true}},
	} {
		cmd, _ := Parse(tc.line, true)
		res := fullResult(cmd)
		if !res.Full || len(res.Fields) != len(tc.want) {
			t.Errorf("%s: %+v", tc.line, res)
		}
		for k, v := range tc.want {
			if res.Fields[k] != v {
				t.Errorf("%s %s: %+v", tc.line, k, res.Fields)
			}
		}
	}
}
