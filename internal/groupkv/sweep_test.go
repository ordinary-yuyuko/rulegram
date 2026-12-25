package groupkv

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
)

func sweepCounts(t *testing.T, db *gorm.DB, gid int64) (keys, members, items int64) {
	t.Helper()
	if err := db.Model(&store.GroupKVKey{}).Where("group_id = ?", gid).Count(&keys).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&store.GroupKVItem{}).Where("group_id = ?", gid).Count(&members).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&store.GroupKVStats{}).Select("items").Where("group_id = ?", gid).Scan(&items).Error; err != nil {
		t.Fatal(err)
	}
	return keys, members, items
}

func TestSweepExpired(t *testing.T) {
	ctx := context.Background()
	t.Run("#44 expired keys and members", func(t *testing.T) {
		db := testdb.Open(t)
		clk := newClock()
		s := New(Options{DB: db, Clock: clk.Now})
		a, b := newGroupRow(t, db, -1), newGroupRow(t, db, -2)
		for _, line := range []string{
			"SET s1 v EX 60", "SADD set a", "SADD set b", "SADD set c", "EXPIRE set 60",
			"SET keep v", "SET later v EX 600", "SADD kset x",
		} {
			mustExec(t, s, a, line)
		}
		mustExec(t, s, b, "SET other v EX 60")
		clk.Add(60 * time.Second)
		if err := s.SweepExpired(ctx); err != nil {
			t.Fatal(err)
		}
		if k, m, n := sweepCounts(t, db, a); k != 5 || m != 4 || n != 7 {
			t.Fatalf("at expiry: keys %d members %d items %d", k, m, n)
		}
		clk.Add(time.Second)
		if err := s.SweepExpired(ctx); err != nil {
			t.Fatal(err)
		}
		if k, m, n := sweepCounts(t, db, a); k != 3 || m != 1 || n != 3 {
			t.Fatalf("after: keys %d members %d items %d", k, m, n)
		}
		for _, line := range []string{"EXISTS keep", "EXISTS later", "SISMEMBER kset x"} {
			if res := mustExec(t, s, a, line); res.Fields["value"] != true {
				t.Errorf("%q: %v", line, res.Fields["value"])
			}
		}
		if k, _, n := sweepCounts(t, db, b); k != 0 || n != 0 {
			t.Fatalf("group b: keys %d items %d", k, n)
		}
	})
	t.Run("#44 more than one round", func(t *testing.T) {
		db := testdb.Open(t)
		clk := newClock()
		s := New(Options{DB: db, Clock: clk.Now})
		gid := newGroupRow(t, db, -1)
		const total = 20*500 + 250
		past := clk.Now().Add(-time.Minute)
		rows := make([]store.GroupKVKey, total)
		for i := range rows {
			rows[i] = store.GroupKVKey{GroupID: gid, Name: fmt.Appendf(nil, "k%05d", i), Type: "string", Value: []byte("v"), Items: 1, ExpiresAt: &past}
		}
		if err := db.Create(&store.GroupKVStats{GroupID: gid, Items: total, Rev: 1}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Omit(clause.Associations).CreateInBatches(rows, 500).Error; err != nil {
			t.Fatal(err)
		}
		mustExec(t, s, gid, "SET keep v")
		if err := s.SweepExpired(ctx); err != nil {
			t.Fatal(err)
		}
		if k, _, n := sweepCounts(t, db, gid); k != 251 || n != 251 {
			t.Fatalf("first round: keys %d items %d", k, n)
		}
		if err := s.SweepExpired(ctx); err != nil {
			t.Fatal(err)
		}
		if k, _, n := sweepCounts(t, db, gid); k != 1 || n != 1 {
			t.Fatalf("second round: keys %d items %d", k, n)
		}
	})
}

func TestSweepPurgeBatch(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	clk := newClock()
	s := New(Options{DB: db, Clock: clk.Now})
	gid := newGroupRow(t, db, -1)
	rows := make([]store.GroupKVKey, 600)
	for i := range rows {
		rows[i] = store.GroupKVKey{GroupID: gid, Name: fmt.Appendf(nil, "k%05d", i), Type: "string", Value: []byte("v"), Items: 1}
	}
	if err := db.Create(&store.GroupKVStats{GroupID: gid, Items: 600, Rev: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Omit(clause.Associations).CreateInBatches(rows, 500).Error; err != nil {
		t.Fatal(err)
	}
	mustExec(t, s, gid, "SADD set a")
	for i, want := range []struct {
		more        bool
		keys, items int64
	}{{true, 101, 101}, {false, 0, 0}} {
		var more bool
		if err := db.Transaction(func(tx *gorm.DB) error {
			var err error
			more, err = PurgeBatch(ctx, tx, gid)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		k, _, n := sweepCounts(t, db, gid)
		if more != want.more || k != want.keys || n != want.items {
			t.Fatalf("batch %d: more %v keys %d items %d", i, more, k, n)
		}
	}
}
