package store_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

func gkvGroup(t *testing.T, db *gorm.DB, chatID int64) int64 {
	t.Helper()
	g := newGroup(t, db, chatID)
	if err := db.Create(&store.GroupKVStats{GroupID: g.ID}).Error; err != nil {
		t.Fatal(err)
	}
	return g.ID
}

func gkvNames(rows []store.GroupKVKey) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = string(r.Name)
	}
	return out
}

func TestGroupKVByteKeys(t *testing.T) {
	db := testutil.OpenTestDB(t)
	gid := gkvGroup(t, db, -1001)
	other := gkvGroup(t, db, -1002)
	names := []string{"b", "a;", "a:1", "a:", "a", "a:0\xff", "a:\xff", "a%", "a_", `a\`, "a:%x", "a:_x", `a:\x`, "\x00z"}
	for _, n := range names {
		if err := db.Create(&store.GroupKVKey{GroupID: gid, Name: []byte(n), Type: "string", Value: []byte(n), Items: 1}).Error; err != nil {
			t.Fatalf("insert %q: %v", n, err)
		}
	}
	if err := db.Create(&store.GroupKVKey{GroupID: other, Name: []byte("a:1"), Type: "string", Items: 1}).Error; err != nil {
		t.Fatal(err)
	}

	for _, n := range []string{"a%", "a_", `a\`, "a:1", "\x00z"} {
		var k store.GroupKVKey
		if err := db.Where("group_id = ? AND name = ?", gid, []byte(n)).Take(&k).Error; err != nil {
			t.Fatalf("get %q: %v", n, err)
		}
		if string(k.Value) != n {
			t.Errorf("get %q: value %q", n, k.Value)
		}
	}
	var none int64
	db.Model(&store.GroupKVKey{}).Where("group_id = ? AND name = ?", gid, []byte("a%x")).Count(&none)
	if none != 0 {
		t.Errorf("a%%x matched %d rows", none)
	}

	var all []store.GroupKVKey
	if err := db.Where("group_id = ?", gid).Order("name").Find(&all).Error; err != nil {
		t.Fatal(err)
	}
	want := []string{"\x00z", "a", "a%", "a:", "a:%x", "a:0\xff", "a:1", "a:\\x", "a:_x", "a:\xff", "a;", `a\`, "a_", "b"}
	if got := gkvNames(all); !equalStrings(got, want) {
		t.Errorf("order %q, want %q", got, want)
	}

	rangeOf := func(lo, hi string) []string {
		var rows []store.GroupKVKey
		if err := db.Where("group_id = ? AND name >= ? AND name < ?", gid, []byte(lo), []byte(hi)).Order("name").Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		return gkvNames(rows)
	}
	for _, c := range []struct {
		lo, hi string
		want   []string
	}{
		{"a:", "a;", []string{"a:", "a:%x", "a:0\xff", "a:1", `a:\x`, "a:_x", "a:\xff"}},
		{"a:1", "a:2", []string{"a:1"}},
		{"a;", "a<", []string{"a;"}},
		{"b", "c", []string{"b"}},
		{"a%", "a&", []string{"a%"}},
		{"a_", "a`", []string{"a_"}},
		{`a\`, "a]", []string{`a\`}},
		{"a:\xff", "a;", []string{"a:\xff"}},
	} {
		if got := rangeOf(c.lo, c.hi); !equalStrings(got, c.want) {
			t.Errorf("range [%q,%q) = %q, want %q", c.lo, c.hi, got, c.want)
		}
	}

	h := sha256.Sum256([]byte("m%"))
	if err := db.Create(&store.GroupKVItem{GroupID: gid, Name: []byte("a%"), FieldHash: h[:], Field: []byte("m%")}).Error; err != nil {
		t.Fatal(err)
	}
	var it store.GroupKVItem
	if err := db.Where("group_id = ? AND name = ? AND field_hash = ?", gid, []byte("a%"), h[:]).Take(&it).Error; err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(it.Field, []byte("m%")) || it.Value != nil {
		t.Errorf("item %+v", it)
	}
	if err := db.Create(&store.GroupKVKey{GroupID: 999999, Name: []byte("x"), Type: "string", Items: 1}).Error; err == nil {
		t.Error("key without a stats row was inserted")
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

var gkvNow = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func gkvTx(t *testing.T, db *gorm.DB, fn func(tx *gorm.DB) error) {
	t.Helper()
	if err := db.Transaction(fn); err != nil {
		t.Fatal(err)
	}
}

func gkvPut(t *testing.T, db *gorm.DB, gid int64, name, typ string, items int64, exp *time.Time, members ...string) {
	t.Helper()
	ctx := context.Background()
	gkvTx(t, db, func(tx *gorm.DB) error {
		if _, err := store.TouchGroupKV(ctx, tx, gid); err != nil {
			return err
		}
		k := store.GroupKVKey{Name: []byte(name), Type: typ, Items: items, ExpiresAt: exp}
		if typ == "string" {
			k.Value = []byte("v:" + name)
		}
		if err := store.PutGroupKVKey(ctx, tx, gid, &k); err != nil {
			return err
		}
		for _, m := range members {
			if err := store.PutGroupKVItem(ctx, tx, gid, &store.GroupKVItem{Name: []byte(name), Field: []byte(m), Value: []byte("x" + m)}); err != nil {
				return err
			}
		}
		return store.AddGroupKVItems(ctx, tx, gid, items)
	})
}

func gkvStats(t *testing.T, db *gorm.DB, gid int64) store.GroupKVStats {
	t.Helper()
	var s store.GroupKVStats
	if err := db.Take(&s, "group_id = ?", gid).Error; err != nil {
		t.Fatal(err)
	}
	return s
}

func gkvCount(t *testing.T, db *gorm.DB, model any, gid int64) int64 {
	t.Helper()
	var n int64
	if err := db.Model(model).Where("group_id = ?", gid).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestGroupKVTouch(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	g := newGroup(t, db, -1)
	for i, want := range []int64{1, 2, 3} {
		var s store.GroupKVStats
		gkvTx(t, db, func(tx *gorm.DB) error {
			var err error
			s, err = store.TouchGroupKV(ctx, tx, g.ID)
			return err
		})
		if s.GroupID != g.ID || s.Rev != want || s.Items != 0 {
			t.Errorf("touch %d: %+v", i, s)
		}
	}
	gkvTx(t, db, func(tx *gorm.DB) error { return store.AddGroupKVItems(ctx, tx, g.ID, 5) })
	gkvTx(t, db, func(tx *gorm.DB) error { return store.AddGroupKVItems(ctx, tx, g.ID, -2) })
	if s := gkvStats(t, db, g.ID); s.Items != 3 || s.Rev != 3 {
		t.Errorf("stats %+v", s)
	}
	err := db.Transaction(func(tx *gorm.DB) error { _, err := store.TouchGroupKV(ctx, tx, 999999); return err })
	if err == nil {
		t.Error("touch of a missing group succeeded")
	}
}

func TestGroupKVKeysAndItems(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	a := newGroup(t, db, -1).ID
	b := newGroup(t, db, -2).ID
	exp := gkvNow.Add(90 * time.Second).Add(1234567 * time.Nanosecond)
	gkvPut(t, db, a, "warn:42", "string", 1, &exp)
	gkvPut(t, db, a, "s", "set", 3, nil, "m1", "m2", "")
	gkvPut(t, db, b, "other", "string", 1, nil)

	k, err := store.GetGroupKVKey(ctx, db, a, []byte("warn:42"))
	if err != nil || k == nil || string(k.Value) != "v:warn:42" || k.Type != "string" || k.Items != 1 || k.ExpiresAt == nil || !k.ExpiresAt.Equal(exp.Truncate(time.Millisecond)) {
		t.Fatalf("get key %+v %v", k, err)
	}
	if k, err := store.GetGroupKVKey(ctx, db, b, []byte("warn:42")); err != nil || k != nil {
		t.Errorf("other group sees key: %+v %v", k, err)
	}
	it, err := store.GetGroupKVItem(ctx, db, a, []byte("s"), []byte(""))
	if err != nil || it == nil || len(it.Field) != 0 || string(it.Value) != "x" {
		t.Fatalf("get empty member %+v %v", it, err)
	}
	if it, err := store.GetGroupKVItem(ctx, db, a, []byte("s"), []byte("m3")); err != nil || it != nil {
		t.Errorf("missing member %+v %v", it, err)
	}
	h := sha256.Sum256([]byte("m1"))
	if err := db.Model(&store.GroupKVItem{}).Where("group_id = ? AND name = ? AND field_hash = ?", a, []byte("s"), h[:]).Update("field", []byte("forged")).Error; err != nil {
		t.Fatal(err)
	}
	if it, err := store.GetGroupKVItem(ctx, db, a, []byte("s"), []byte("m1")); err != nil || it != nil {
		t.Errorf("hash match without field match: %+v %v", it, err)
	}

	gkvTx(t, db, func(tx *gorm.DB) error {
		k := store.GroupKVKey{Name: []byte("warn:42"), Type: "string", Value: []byte("2"), Items: 1}
		return store.PutGroupKVKey(ctx, tx, a, &k)
	})
	if k, _ := store.GetGroupKVKey(ctx, db, a, []byte("warn:42")); k == nil || string(k.Value) != "2" || k.ExpiresAt != nil {
		t.Errorf("upsert key %+v", k)
	}
	gkvTx(t, db, func(tx *gorm.DB) error {
		return store.PutGroupKVItem(ctx, tx, a, &store.GroupKVItem{Name: []byte("s"), Field: []byte("m2"), Value: []byte("new")})
	})
	if it, _ := store.GetGroupKVItem(ctx, db, a, []byte("s"), []byte("m2")); it == nil || string(it.Value) != "new" {
		t.Errorf("upsert item %+v", it)
	}

	gkvTx(t, db, func(tx *gorm.DB) error { return store.DeleteGroupKVItem(ctx, tx, a, []byte("s"), []byte("m2")) })
	items, err := store.ListGroupKVItems(ctx, db, a, []byte("s"), 0, 10)
	if err != nil || len(items) != 2 {
		t.Fatalf("items after delete %d %v", len(items), err)
	}
	gkvTx(t, db, func(tx *gorm.DB) error {
		if err := store.DeleteGroupKVKey(ctx, tx, b, []byte("s")); err != nil {
			return err
		}
		return store.DeleteGroupKVItem(ctx, tx, b, []byte("s"), []byte(""))
	})
	if n := gkvCount(t, db, &store.GroupKVItem{}, a); n != 2 {
		t.Errorf("other group deleted members: %d left", n)
	}
	gkvTx(t, db, func(tx *gorm.DB) error { return store.DeleteGroupKVKey(ctx, tx, a, []byte("s")) })
	if k, _ := store.GetGroupKVKey(ctx, db, a, []byte("s")); k != nil {
		t.Error("key left")
	}
	if n := gkvCount(t, db, &store.GroupKVItem{}, a); n != 0 {
		t.Errorf("members left: %d", n)
	}
	if n := gkvCount(t, db, &store.GroupKVKey{}, b); n != 1 {
		t.Errorf("other group keys %d", n)
	}
}

func TestGroupKVListItems(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	a := newGroup(t, db, -1).ID
	gkvPut(t, db, a, "h", "hash", 5, nil, "a", "b", "c", "d", "e")
	var all [][]byte
	for off := 0; off < 6; off += 2 {
		page, err := store.ListGroupKVItems(ctx, db, a, []byte("h"), off, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range page {
			all = append(all, it.FieldHash)
		}
	}
	if len(all) != 5 {
		t.Fatalf("paged %d members", len(all))
	}
	for i := 1; i < len(all); i++ {
		if bytes.Compare(all[i-1], all[i]) >= 0 {
			t.Errorf("not in primary key order at %d", i)
		}
	}
}

func TestGroupKVExpiredAndList(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	a := newGroup(t, db, -1).ID
	b := newGroup(t, db, -2).ID
	past := gkvNow.Add(-time.Second)
	future := gkvNow.Add(time.Hour)
	gkvPut(t, db, a, "a:", "string", 1, nil)
	gkvPut(t, db, a, "a:1", "set", 4, &past, "1", "2", "3", "4")
	gkvPut(t, db, a, "a:2", "string", 1, &future)
	gkvPut(t, db, a, "a;", "string", 1, nil)
	gkvPut(t, db, a, "b", "string", 1, &past)
	gkvPut(t, db, a, "\xff", "string", 1, nil)
	gkvPut(t, db, a, "c\xff", "string", 1, nil)
	gkvPut(t, db, a, "c\xff\xff", "string", 1, nil)
	gkvPut(t, db, a, "d", "string", 1, nil)
	gkvPut(t, db, b, "a:9", "string", 1, &past)

	if n, err := store.SumExpiredGroupKV(ctx, db, a, gkvNow); err != nil || n != 5 {
		t.Errorf("expired a = %d %v", n, err)
	}
	if n, err := store.SumExpiredGroupKV(ctx, db, a, past); err != nil || n != 0 {
		t.Errorf("expired at the exact instant = %d %v", n, err)
	}

	list := func(prefix string, off, lim int) ([]string, int64) {
		t.Helper()
		rows, total, err := store.ListGroupKVKeys(ctx, db, a, []byte(prefix), gkvNow, off, lim)
		if err != nil {
			t.Fatal(err)
		}
		return gkvNames(rows), total
	}
	for _, c := range []struct {
		prefix string
		want   []string
	}{
		{"a:", []string{"a:", "a:2"}},
		{"a:1", nil},
		{"a;", []string{"a;"}},
		{"b", nil},
		{"c\xff", []string{"c\xff", "c\xff\xff"}},
		{"\xff", []string{"\xff"}},
		{"", []string{"a:", "a:2", "a;", "c\xff", "c\xff\xff", "d", "\xff"}},
	} {
		got, total := list(c.prefix, 0, 100)
		if !equalStrings(got, c.want) && !(len(got) == 0 && len(c.want) == 0) || total != int64(len(c.want)) {
			t.Errorf("prefix %q = %q (%d), want %q", c.prefix, got, total, c.want)
		}
	}
	if got, total := list("", 2, 3); !equalStrings(got, []string{"a;", "c\xff", "c\xff\xff"}) || total != 7 {
		t.Errorf("page = %q %d", got, total)
	}

	usage, err := store.GroupKVUsage(ctx, db, []int64{a, b, 999999}, gkvNow)
	if err != nil {
		t.Fatal(err)
	}
	if u := usage[a]; u.Items != 12 || u.Expired != 5 {
		t.Errorf("usage a %+v", u)
	}
	if u := usage[b]; u.Items != 1 || u.Expired != 1 {
		t.Errorf("usage b %+v", u)
	}
	if u, ok := usage[999999]; ok {
		t.Errorf("usage of a group without rows %+v", u)
	}
}

func TestGroupKVDeleteBatch(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenTestDB(t)
	a := newGroup(t, db, -1).ID
	b := newGroup(t, db, -2).ID
	past := gkvNow.Add(-time.Second)
	for _, n := range []string{"e1", "e2", "e3"} {
		gkvPut(t, db, a, n, "set", 2, &past, "x", "y")
	}
	gkvPut(t, db, a, "live", "string", 1, nil)
	gkvPut(t, db, b, "e1", "set", 2, &past, "x", "y")

	batch := func(only bool, limit int) (int64, bool) {
		t.Helper()
		var n int64
		var more bool
		gkvTx(t, db, func(tx *gorm.DB) error {
			var err error
			n, more, err = store.DeleteGroupKVBatch(ctx, tx, a, only, gkvNow, limit)
			return err
		})
		return n, more
	}
	if n, more := batch(true, 2); n != 4 || !more {
		t.Errorf("first expired batch %d %v", n, more)
	}
	if n, more := batch(true, 2); n != 2 || more {
		t.Errorf("second expired batch %d %v", n, more)
	}
	if n, more := batch(true, 2); n != 0 || more {
		t.Errorf("empty expired batch %d %v", n, more)
	}
	if k, _ := store.GetGroupKVKey(ctx, db, a, []byte("live")); k == nil {
		t.Error("live key deleted by an expired-only batch")
	}
	if n := gkvCount(t, db, &store.GroupKVItem{}, a); n != 0 {
		t.Errorf("members left %d", n)
	}
	if n, more := batch(false, 2); n != 1 || more {
		t.Errorf("full batch %d %v", n, more)
	}
	if gkvCount(t, db, &store.GroupKVKey{}, b) != 1 || gkvCount(t, db, &store.GroupKVItem{}, b) != 2 {
		t.Error("other group touched")
	}
}
