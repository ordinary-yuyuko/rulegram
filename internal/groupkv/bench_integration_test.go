//go:build integration

package groupkv

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
)

func BenchmarkGroupKV(b *testing.B) {
	const groups, perGroup = 100, 4000
	ctx := context.Background()
	db := testdb.Open(b)
	s := New(Options{DB: db, Clock: newClock().Now})
	start := time.Now()
	gids := make([]int64, groups)
	unlimited := Unlimited
	for g := range gids {
		row := &store.Group{ChatID: int64(-1000 - g), Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC()}
		if err := store.CreateGroup(ctx, db, row); err != nil {
			b.Fatal(err)
		}
		gids[g] = row.ID
		if err := s.SetGroup(ctx, row.ID, GroupSettings{ItemLimit: &unlimited}); err != nil {
			b.Fatal(err)
		}
		if _, err := store.TouchGroupKV(ctx, db, row.ID); err != nil {
			b.Fatal(err)
		}
		keys := make([]store.GroupKVKey, perGroup)
		for i := range keys {
			keys[i] = store.GroupKVKey{GroupID: row.ID, Name: []byte(fmt.Sprintf("k:%d", i)), Type: "string", Value: []byte("1"), Items: 1}
		}
		if err := db.WithContext(ctx).CreateInBatches(keys, 500).Error; err != nil {
			b.Fatal(err)
		}
		if err := store.SetGroupKVItems(ctx, db, row.ID, perGroup); err != nil {
			b.Fatal(err)
		}
	}
	b.Logf("setup %d groups x %d items: %s", groups, perGroup, time.Since(start))

	for _, op := range []string{"GET", "INCR"} {
		b.Run(op, func(b *testing.B) {
			reqs := make([]Request, 1000)
			for i := range reqs {
				reqs[i] = request(b, gids[i%groups], fmt.Sprintf("%s k:%d", op, (i*7919)%perGroup))
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := s.Exec(ctx, reqs[i%len(reqs)]); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
