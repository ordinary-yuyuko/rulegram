package groupkv

import (
	"bytes"
	"context"
	"os"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/rulegram/internal/store"
	"github.com/madousho-ai/rulegram/internal/testutil/testdb"
)

func fillDumpGroup(t *testing.T, s *Service, gid int64) {
	t.Helper()
	ctx := context.Background()
	for _, line := range []string{
		"SET plain v", "INCR counter", "INCR counter", "SET ttl x EX 600", "SET px y PX 1500",
		"SADD set a", "SADD set b", "SADD set \"\"", "HSET hash f1 v1", "HSET hash \"\" \"\"", "HINCRBY hash n 7",
		"SADD gone a", "EXPIRE gone 1",
	} {
		if _, err := s.Exec(ctx, request(t, gid, line)); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
	}
	set, _ := Parse("SET k v", true)
	if _, err := s.Exec(ctx, Request{GroupID: gid, Cmd: set, Args: [][]byte{[]byte("bin"), {0, 0xff, 'x', 0}}}); err != nil {
		t.Fatal(err)
	}
}

func equalDumps(t *testing.T, got, want Dump) {
	t.Helper()
	if got.Items != want.Items || len(got.Keys) != len(want.Keys) {
		t.Fatalf("items %d/%d keys %d/%d", got.Items, want.Items, len(got.Keys), len(want.Keys))
	}
	for i, w := range want.Keys {
		g := got.Keys[i]
		sameExp := (g.ExpiresAt == nil) == (w.ExpiresAt == nil) && (g.ExpiresAt == nil || g.ExpiresAt.Equal(*w.ExpiresAt))
		if !bytes.Equal(g.Name, w.Name) || g.Type != w.Type || !bytes.Equal(g.Value, w.Value) || g.Items != w.Items || !sameExp || len(g.Members) != len(w.Members) {
			t.Fatalf("key %d: %+v, want %+v", i, g, w)
		}
		for j, wm := range w.Members {
			gm := g.Members[j]
			if !bytes.Equal(gm.Field, wm.Field) || !bytes.Equal(gm.Value, wm.Value) || (gm.Value == nil) != (wm.Value == nil) {
				t.Fatalf("key %q member %d: %+v, want %+v", w.Name, j, gm, wm)
			}
		}
	}
}

func dumpOf(t *testing.T, s *Service, gid int64) Dump {
	t.Helper()
	d, err := s.Dump(context.Background(), gid)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func clearGroup(t *testing.T, db *gorm.DB, gid int64) {
	t.Helper()
	ctx := context.Background()
	if err := db.Transaction(func(tx *gorm.DB) error {
		if _, err := store.TouchGroupKV(ctx, tx, gid); err != nil {
			return err
		}
		n, _, err := store.DeleteGroupKVBatch(ctx, tx, gid, false, time.Time{}, 1000)
		if err != nil {
			return err
		}
		return store.AddGroupKVItems(ctx, tx, gid, -n)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestDumpRestore(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	clk := newClock()
	s := New(Options{DB: db, Clock: clk.Now})
	a, b := newGroupRow(t, db, -1), newGroupRow(t, db, -2)
	fillDumpGroup(t, s, a)
	clk.Add(2 * time.Second)
	before := dumpOf(t, s, a)
	if before.Items != 12 || len(before.Keys) != 8 {
		t.Fatalf("dump %d items %d keys", before.Items, len(before.Keys))
	}
	st, _ := s.Status(ctx, a)

	clearGroup(t, db, a)
	if d := dumpOf(t, s, a); len(d.Keys) != 0 || d.Items != 0 {
		t.Fatalf("not cleared: %+v", d)
	}
	if err := s.Restore(ctx, a, before); err != nil {
		t.Fatal(err)
	}
	equalDumps(t, dumpOf(t, s, a), before)
	if got, _ := s.Status(ctx, a); got != st {
		t.Errorf("status %+v, want %+v", got, st)
	}
	if res := mustExec(t, s, a, "TTL ttl"); res.Fields["value"] != int64(598) {
		t.Errorf("TTL after restore %v", res.Fields["value"])
	}

	if _, err := s.Exec(ctx, request(t, b, "SET stale 1")); err != nil {
		t.Fatal(err)
	}
	if err := s.Restore(ctx, b, before); err != nil {
		t.Fatal(err)
	}
	equalDumps(t, dumpOf(t, s, b), before)
	if res := mustExec(t, s, b, "EXISTS stale"); res.Fields["value"] != false {
		t.Error("restore kept old keys")
	}
}

func mustExec(t *testing.T, s *Service, gid int64, line string) Result {
	t.Helper()
	res, err := s.Exec(context.Background(), request(t, gid, line))
	if err != nil {
		t.Fatalf("%q: %v", line, err)
	}
	return res
}

// Runs only when PostgreSQL is configured (RULEGRAM_TEST_PG_DSN); SQLite is always available.
func TestDumpAcrossDatabases(t *testing.T) {
	if os.Getenv("RULEGRAM_TEST_PG_DSN") == "" {
		t.Skip("needs both databases: set RULEGRAM_TEST_PG_DSN")
	}
	ctx := context.Background()
	t.Setenv("RULEGRAM_TEST_DB", "sqlite")
	lite := testdb.Open(t)
	t.Setenv("RULEGRAM_TEST_DB", "postgres")
	pg := testdb.Open(t)
	clk := newClock()
	for name, c := range map[string]struct{ from, to *gorm.DB }{"sqlite to postgres": {lite, pg}, "postgres to sqlite": {pg, lite}} {
		t.Run(name, func(t *testing.T) {
			src, dst := New(Options{DB: c.from, Clock: clk.Now}), New(Options{DB: c.to, Clock: clk.Now})
			from := newGroupRow(t, c.from, -10)
			newGroupRow(t, c.to, -20)
			to := newGroupRow(t, c.to, -30)
			fillDumpGroup(t, src, from)
			d := dumpOf(t, src, from)
			if err := dst.Restore(ctx, to, d); err != nil {
				t.Fatal(err)
			}
			equalDumps(t, dumpOf(t, dst, to), d)
			if got, want := mustExec(t, dst, to, "GET counter"), mustExec(t, src, from, "GET counter"); got.Fields["value"] != want.Fields["value"] {
				t.Errorf("counter %v, want %v", got.Fields, want.Fields)
			}
		})
	}
}
