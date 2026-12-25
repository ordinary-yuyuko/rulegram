package groupkv

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
)

//go:fix inline
func sp(s string) *string { return new(s) }

//go:fix inline
func i64p(n int64) *int64 { return new(n) }

func wantInput(t *testing.T, err error, field, code string) {
	t.Helper()
	var ie *InputError
	if !errors.As(err, &ie) || len(ie.Fields) != 1 || ie.Fields[0] != (FieldError{field, code}) {
		t.Fatalf("want %s %s, got %v %+v", field, code, err, ie)
	}
}

func entryNames(es []Entry) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.Name
	}
	return out
}

func TestManageList(t *testing.T) {
	ctx := context.Background()
	r := newSvcRig(t)
	gid, other := r.group(-1), r.group(-2)
	for _, line := range []string{
		"SET warn:2 1", "SET warn:10 1 EX 600", "SADD seen:1 a", "SADD seen:1 b", "HSET h:x f v", "HSET h:x g w",
		"SET gone v EX 5", "SET plain v",
	} {
		r.ok(gid, line)
	}
	r.ok(other, "SET warn:3 1")
	r.clk.Add(10 * time.Second)

	es, total, err := r.s.List(ctx, gid, "", 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"h:x", "plain", "seen:1", "warn:10", "warn:2"}; total != 5 || !reflect.DeepEqual(entryNames(es), want) {
		t.Fatalf("all: %v %d", entryNames(es), total)
	}
	byName := map[string]Entry{}
	for _, e := range es {
		byName[e.Name] = e
	}
	exp := newClock().Now().Add(600 * time.Second)
	if e := byName["warn:10"]; e.Type != "string" || e.Items != 1 || e.ExpiresAt == nil || !e.ExpiresAt.Equal(exp) || e.Value != nil {
		t.Fatalf("warn:10 %+v", e)
	}
	if e := byName["seen:1"]; e.Type != "set" || e.Items != 2 || e.ExpiresAt != nil {
		t.Fatalf("seen:1 %+v", e)
	}
	if e := byName["h:x"]; e.Type != "hash" || e.Items != 2 {
		t.Fatalf("h:x %+v", e)
	}

	es, total, err = r.s.List(ctx, gid, "warn:", 0, 50)
	if err != nil || total != 2 || !reflect.DeepEqual(entryNames(es), []string{"warn:10", "warn:2"}) {
		t.Fatalf("prefix: %v %d %v", entryNames(es), total, err)
	}
	es, total, err = r.s.List(ctx, gid, "", 2, 2)
	if err != nil || total != 5 || !reflect.DeepEqual(entryNames(es), []string{"seen:1", "warn:10"}) {
		t.Fatalf("page: %v %d %v", entryNames(es), total, err)
	}
}

func TestManageOddNames(t *testing.T) {
	ctx := context.Background()
	r := newSvcRig(t)
	gid := r.group(-1)
	for _, name := range []string{"a/b?c#d%e", "警告:张三"} {
		if _, err := r.s.Edit(ctx, gid, Edit{Op: OpSetString, Name: name, Value: new("v1")}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.s.Edit(ctx, gid, Edit{Op: OpSetString, Name: name, Value: new("v2")}); err != nil {
			t.Fatal(err)
		}
		e, err := r.s.Get(ctx, gid, name)
		if err != nil || e.Name != name || e.Value == nil || *e.Value != "v2" {
			t.Fatalf("%q: %+v %v", name, e, err)
		}
		es, _, err := r.s.List(ctx, gid, name, 0, 50)
		if err != nil || len(es) != 1 || es[0].Name != name {
			t.Fatalf("%q list: %+v %v", name, es, err)
		}
		res, err := r.s.Edit(ctx, gid, Edit{Op: OpDelete, Name: name})
		if err != nil || res.Fields["value"] != int64(1) {
			t.Fatalf("%q delete: %+v %v", name, res, err)
		}
		if _, err := r.s.Get(ctx, gid, name); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("%q after delete: %v", name, err)
		}
	}
}

func TestManageGetAndMembers(t *testing.T) {
	ctx := context.Background()
	r := newSvcRig(t)
	gid := r.group(-1)
	r.ok(gid, "SET s hello")
	r.ok(gid, "SET short v EX 5")
	for i := range 100 {
		r.ok(gid, fmt.Sprintf("SADD set m%d", i))
	}
	r.ok(gid, "HSET h f1 v1")
	r.ok(gid, "HSET h f2 v2")

	e, err := r.s.Get(ctx, gid, "s")
	if err != nil || e.Type != "string" || e.Items != 1 || e.Value == nil || *e.Value != "hello" {
		t.Fatalf("s %+v %v", e, err)
	}
	if e, err := r.s.Get(ctx, gid, "set"); err != nil || e.Type != "set" || e.Items != 100 || e.Value != nil {
		t.Fatalf("set %+v %v", e, err)
	}
	if _, err := r.s.Get(ctx, gid, "missing"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing %v", err)
	}
	r.clk.Add(10 * time.Second)
	if _, err := r.s.Get(ctx, gid, "short"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expired %v", err)
	}
	if _, err := r.s.Get(ctx, gid, ""); err == nil {
		t.Fatal("empty name accepted")
	} else {
		wantInput(t, err, "name", "required")
	}

	seen := map[string]bool{}
	for off := 0; off < 100; off += 30 {
		ms, total, err := r.s.Members(ctx, gid, "set", off, 30)
		if err != nil || total != 100 {
			t.Fatalf("members at %d: %d %v", off, total, err)
		}
		for _, m := range ms {
			if m.Value != nil || seen[m.Member] {
				t.Fatalf("member %+v", m)
			}
			seen[m.Member] = true
		}
	}
	if len(seen) != 100 {
		t.Fatalf("members %d", len(seen))
	}
	ms, total, err := r.s.Members(ctx, gid, "h", 0, 50)
	got := map[string]string{}
	for _, m := range ms {
		if m.Value == nil {
			t.Fatalf("hash member without value %+v", m)
		}
		got[m.Member] = *m.Value
	}
	if err != nil || total != 2 || !reflect.DeepEqual(got, map[string]string{"f1": "v1", "f2": "v2"}) {
		t.Fatalf("hash %v %d %v", got, total, err)
	}
	_, _, err = r.s.Members(ctx, gid, "s", 0, 50)
	wantReason(t, err, ReasonWrongType)
	if _, _, err := r.s.Members(ctx, gid, "missing", 0, 50); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing members %v", err)
	}
}

func TestManageInvalidUTF8(t *testing.T) {
	ctx := context.Background()
	r := newSvcRig(t)
	gid := r.group(-1)
	if err := r.db.Transaction(func(tx *gorm.DB) error {
		if _, err := store.TouchGroupKV(ctx, tx, gid); err != nil {
			return err
		}
		if err := store.PutGroupKVKey(ctx, tx, gid, &store.GroupKVKey{Name: []byte("bin"), Type: "string", Value: []byte("a\xffb\xfe"), Items: 1}); err != nil {
			return err
		}
		if err := store.PutGroupKVKey(ctx, tx, gid, &store.GroupKVKey{Name: []byte("bh"), Type: "hash", Items: 1}); err != nil {
			return err
		}
		if err := store.PutGroupKVItem(ctx, tx, gid, &store.GroupKVItem{Name: []byte("bh"), Field: []byte("f\xff"), Value: []byte("\xc3")}); err != nil {
			return err
		}
		return store.AddGroupKVItems(ctx, tx, gid, 2)
	}); err != nil {
		t.Fatal(err)
	}
	if e, err := r.s.Get(ctx, gid, "bin"); err != nil || *e.Value != "a\uFFFDb\uFFFD" {
		t.Fatalf("value %q %v", *e.Value, err)
	}
	ms, _, err := r.s.Members(ctx, gid, "bh", 0, 10)
	if err != nil || len(ms) != 1 || ms[0].Member != "f\uFFFD" || *ms[0].Value != "\uFFFD" {
		t.Fatalf("members %+v %v", ms, err)
	}
}

func TestManageEditOps(t *testing.T) {
	ctx := context.Background()
	r := newSvcRig(t)
	gid := r.group(-1)
	edit := func(e Edit) Result {
		t.Helper()
		res, err := r.s.Edit(ctx, gid, e)
		if err != nil {
			t.Fatalf("%+v: %v", e, err)
		}
		return res
	}
	start := r.clk.Now()
	if res := edit(Edit{Op: OpSetString, Name: "s", Value: new("v"), ExpiresIn: new(int64(600))}); res.Fields["ok"] != true || res.Full {
		t.Fatalf("set %+v", res)
	}
	if e, _ := r.s.Get(ctx, gid, "s"); !e.ExpiresAt.Equal(start.Add(600 * time.Second)) {
		t.Fatalf("set ex %+v", e)
	}
	edit(Edit{Op: OpSetString, Name: "s", Value: new("w"), KeepExpiry: true})
	if e, _ := r.s.Get(ctx, gid, "s"); *e.Value != "w" || e.ExpiresAt == nil {
		t.Fatalf("keep expiry %+v", e)
	}
	edit(Edit{Op: OpSetString, Name: "s", Value: new("x")})
	if e, _ := r.s.Get(ctx, gid, "s"); *e.Value != "x" || e.ExpiresAt != nil {
		t.Fatalf("plain set %+v", e)
	}
	if res := edit(Edit{Op: OpAddMember, Name: "list:trusted", Member: new("42")}); res.Fields["value"] != int64(1) {
		t.Fatalf("sadd %+v", res)
	}
	if r.value(gid, "SISMEMBER list:trusted 42") != true {
		t.Fatal("member not visible to commands")
	}
	if res := edit(Edit{Op: OpRemoveMember, Name: "list:trusted", Member: new("7")}); res.Fields["value"] != int64(0) {
		t.Fatalf("srem missing %+v", res)
	}
	if res := edit(Edit{Op: OpRemoveMember, Name: "list:trusted", Member: new("42")}); res.Fields["value"] != int64(1) {
		t.Fatalf("srem %+v", res)
	}
	edit(Edit{Op: OpSetField, Name: "h", Field: new("f"), Value: new("1")})
	if r.value(gid, "HGET h f") != "1" {
		t.Fatal("hset not visible")
	}
	if res := edit(Edit{Op: OpRemoveField, Name: "h", Field: new("f")}); res.Fields["value"] != int64(1) {
		t.Fatalf("hdel %+v", res)
	}
	r.ok(gid, "SADD set a")
	if res := edit(Edit{Op: OpSetExpiry, Name: "set", ExpiresIn: new(int64(60))}); res.Fields["value"] != int64(1) {
		t.Fatalf("expire %+v", res)
	}
	if r.value(gid, "TTL set") != int64(60) {
		t.Fatal("expire not visible")
	}
	if res := edit(Edit{Op: OpClearExpiry, Name: "set"}); res.Fields["value"] != int64(1) {
		t.Fatalf("persist %+v", res)
	}
	if r.value(gid, "TTL set") != int64(-1) {
		t.Fatal("persist not visible")
	}
	if res := edit(Edit{Op: OpDelete, Name: "set"}); res.Fields["value"] != int64(1) {
		t.Fatalf("del %+v", res)
	}
	if res := edit(Edit{Op: OpDelete, Name: "set"}); res.Fields["value"] != int64(0) {
		t.Fatalf("del missing %+v", res)
	}
	_, err := r.s.Edit(ctx, gid, Edit{Op: OpAddMember, Name: "s", Member: new("a")})
	wantReason(t, err, ReasonWrongType)
	_, err = r.s.Edit(ctx, gid, Edit{Op: OpSetField, Name: "s", Field: new("a"), Value: new("b")})
	wantReason(t, err, ReasonWrongType)

	r.ok(gid, "SET disabled 1")
	n := 1
	if err := r.s.SetGroup(ctx, gid, GroupSettings{ItemLimit: &n, Disabled: true}); err != nil {
		t.Fatal(err)
	}
	if res, err := r.s.Edit(ctx, gid, Edit{Op: OpDelete, Name: "disabled"}); err != nil || res.Fields["value"] != int64(1) {
		t.Fatalf("delete while disabled %+v %v", res, err)
	}
}

func TestManageEditInvalid(t *testing.T) {
	ctx := context.Background()
	r := newSvcRig(t)
	gid := r.group(-1)
	big := strings.Repeat("x", MaxValueBytes+1)
	for _, c := range []struct {
		e           Edit
		field, code string
	}{
		{Edit{Op: "rename", Name: "a"}, "op", "unknown_value"},
		{Edit{Op: OpSetString, Value: new("v")}, "name", "required"},
		{Edit{Op: OpSetString, Name: "a b", Value: new("v")}, "name", "invalid_chars"},
		{Edit{Op: OpSetString, Name: strings.Repeat("k", MaxKeyBytes+1), Value: new("v")}, "name", "too_large"},
		{Edit{Op: OpSetString, Name: "a"}, "value", "required"},
		{Edit{Op: OpSetString, Name: "a", Value: new(big)}, "value", "too_large"},
		{Edit{Op: OpSetString, Name: "a", Value: new("v"), ExpiresIn: new(int64(0))}, "expires_in", "out_of_range"},
		{Edit{Op: OpSetString, Name: "a", Value: new("v"), ExpiresIn: new(int64(60)), KeepExpiry: true}, "keep_expiry", "out_of_range"},
		{Edit{Op: OpAddMember, Name: "a"}, "member", "required"},
		{Edit{Op: OpAddMember, Name: "a", Member: new(big)}, "member", "too_large"},
		{Edit{Op: OpSetField, Name: "a", Value: new("v")}, "field", "required"},
		{Edit{Op: OpSetField, Name: "a", Field: new("f")}, "value", "required"},
		{Edit{Op: OpSetExpiry, Name: "a"}, "expires_in", "required"},
		{Edit{Op: OpSetExpiry, Name: "a", ExpiresIn: new(int64(-5))}, "expires_in", "out_of_range"},
		{Edit{Op: OpSetExpiry, Name: "a", ExpiresIn: new(int64(1 << 62))}, "expires_in", "out_of_range"},
	} {
		_, err := r.s.Edit(ctx, gid, c.e)
		wantInput(t, err, c.field, c.code)
	}
	if st := r.status(gid); st.Used != 0 {
		t.Fatalf("invalid edits wrote %+v", st)
	}
}

func TestManageEditFullAndExists(t *testing.T) {
	ctx := context.Background()
	r := newSvcRig(t)
	gid := r.group(-1)
	r.ok(gid, "SET a 1")
	r.ok(gid, "SET b 1")
	r.limit(gid, 2)
	_, err := r.s.Edit(ctx, gid, Edit{Op: OpSetString, Name: "c", Value: new("v")})
	wantReason(t, err, ReasonFull)
	_, err = r.s.Edit(ctx, gid, Edit{Op: OpAddMember, Name: "set", Member: new("m")})
	wantReason(t, err, ReasonFull)
	if res, err := r.s.Edit(ctx, gid, Edit{Op: OpSetString, Name: "a", Value: new("2")}); err != nil || res.Full {
		t.Fatalf("change existing %+v %v", res, err)
	}
	_, err = r.s.Edit(ctx, gid, Edit{Op: OpSetString, Name: "a", Value: new("3"), IfAbsent: true})
	wantReason(t, err, ReasonExists)
	if r.value(gid, "GET a") != "2" {
		t.Fatal("if_absent overwrote the value")
	}
}

func clearSeed(t *testing.T, db *gorm.DB, gid int64, n int) {
	t.Helper()
	ctx := context.Background()
	if err := db.Transaction(func(tx *gorm.DB) error {
		if _, err := store.TouchGroupKV(ctx, tx, gid); err != nil {
			return err
		}
		for i := range n {
			if err := store.PutGroupKVKey(ctx, tx, gid, &store.GroupKVKey{Name: fmt.Appendf(nil, "k%05d", i), Type: "string", Value: []byte("v"), Items: 1}); err != nil {
				return err
			}
		}
		return store.AddGroupKVItems(ctx, tx, gid, int64(n))
	}); err != nil {
		t.Fatal(err)
	}
}

func TestManageClear(t *testing.T) {
	ctx := context.Background()
	r := newSvcRig(t)
	gid, other := r.group(-1), r.group(-2)
	r.limit(gid, Unlimited)
	clearSeed(t, r.db, gid, 2001)
	r.ok(gid, "SADD set a")
	r.ok(gid, "SADD set b")
	r.ok(gid, "HSET h f v")
	r.ok(other, "SET k00001 v")
	r.ok(other, "SADD set a")

	n, err := r.s.Clear(ctx, gid)
	if err != nil || n != 2004 {
		t.Fatalf("clear %d %v", n, err)
	}
	if k, m, items := sweepCounts(t, r.db, gid); k != 0 || m != 0 || items != 0 {
		t.Fatalf("after clear keys %d members %d items %d", k, m, items)
	}
	if k, m, items := sweepCounts(t, r.db, other); k != 2 || m != 1 || items != 2 {
		t.Fatalf("other group keys %d members %d items %d", k, m, items)
	}
	if n, err := r.s.Clear(ctx, gid); err != nil || n != 0 {
		t.Fatalf("clear empty %d %v", n, err)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	clearSeed(t, r.db, gid, 3)
	if _, err := r.s.Clear(gone, gid); err == nil {
		t.Fatal("clear with a cancelled ctx succeeded")
	}
}

func newRateFix(t *testing.T) (*Service, *miniredis.Miniredis, int64) {
	t.Helper()
	r := newSvcRig(t)
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	return New(Options{DB: r.db, KV: kv.NewStore(rc), Clock: r.clk.Now}), mr, r.group(-1)
}

func TestManageRateLimits(t *testing.T) {
	ctx := context.Background()
	s, mr, gid := newRateFix(t)
	for i := range 30 {
		if err := s.AllowWrite(ctx, gid); err != nil {
			t.Fatalf("write %d: %v", i+1, err)
		}
	}
	err := s.AllowWrite(ctx, gid)
	var rl *RateLimitedError
	if !errors.As(err, &rl) || rl.RetryAfter <= 0 || rl.RetryAfter > time.Minute {
		t.Fatalf("31st write %v", err)
	}
	for i := range 120 {
		if err := s.AllowView(ctx, gid); err != nil {
			t.Fatalf("view %d: %v", i+1, err)
		}
	}
	if err := s.AllowView(ctx, gid); !errors.As(err, &rl) {
		t.Fatalf("121st view %v", err)
	}
	if err := s.AllowWrite(ctx, gid+1); err != nil {
		t.Fatalf("other group %v", err)
	}
	mr.Close()
	wantReason(t, s.AllowWrite(ctx, gid), ReasonUnavailable)
	wantReason(t, s.AllowView(ctx, gid), ReasonUnavailable)
}

func TestManageOverviews(t *testing.T) {
	ctx := context.Background()
	r := newSvcRig(t)
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	s := New(Options{DB: r.db, KV: kv.NewStore(rc), Clock: r.clk.Now})
	a, b, c := r.group(-1), r.group(-2), r.group(-3)
	r.ok(a, "SET x 1")
	r.ok(a, "SADD set m1")
	r.ok(a, "SADD set m2")
	r.ok(a, "SET gone v EX 5")
	n := 5000
	if err := s.SetGroup(ctx, b, GroupSettings{ItemLimit: &n, Disabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkBusy(ctx, 1, a, "n1", "N", r.clk.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkBusy(ctx, 2, a, "n1", "N", r.clk.Now()); err != nil {
		t.Fatal(err)
	}
	r.clk.Add(10 * time.Second)
	got, err := s.Overviews(ctx, []int64{a, b, c})
	if err != nil {
		t.Fatal(err)
	}
	want := map[int64]Overview{
		a: {Used: 3, Limit: 2000, Busy24h: 2},
		b: {Used: 0, Limit: 5000, Disabled: true},
		c: {Used: 0, Limit: 2000},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("overviews %+v", got)
	}
	mr.Close()
	got, err = s.Overviews(ctx, []int64{a})
	if err != nil || got[a] != (Overview{Used: 3, Limit: 2000}) {
		t.Fatalf("without valkey %+v %v", got, err)
	}
}
