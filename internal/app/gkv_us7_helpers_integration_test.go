//go:build integration

package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
	"gorm.io/gorm/clause"

	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/retention"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

type gkv7Env struct {
	*gkvEnv

	m8 *m8bEnv
}

func gkv7Start(t *testing.T, chat int64) *gkv7Env {
	t.Helper()
	gclk := &gkvClock{now: time.Now().UTC()}
	rclk := newTestClock()
	pe := plStart(t, chat, models.ChatTypeSupergroup, func(o *testutil.AppOptions) {
		o.TuneGroupKV = func(g *groupkv.Options) { g.Clock = gclk.Now }
		o.TuneRetention = func(r *retention.Options) { r.Clock = rclk.Now }
		o.TuneBlueprint = func(b *blueprint.Options) { b.GCGrace = time.Nanosecond }
		m8bAfterLeft(time.Hour)(o)
	})
	return &gkv7Env{gkvEnv: &gkvEnv{plEnv: pe, clk: gclk, actives: map[int64][]int64{}, writers: map[int64]gkvWriter{}}, m8: &m8bEnv{plEnv: pe, clk: rclk}}
}

func (e *gkv7Env) gkv7Rows(t *testing.T, gid int64) (keys, members, stats int64) {
	t.Helper()
	return e.m8.count(t, &store.GroupKVKey{}, "group_id = ?", gid),
		e.m8.count(t, &store.GroupKVItem{}, "group_id = ?", gid),
		e.m8.count(t, &store.GroupKVStats{}, "group_id = ?", gid)
}

func (e *gkv7Env) gkv7Fill(t *testing.T, gid int64, sets int) {
	t.Helper()
	ctx := context.Background()
	if err := e.DB.WithContext(ctx).Create(&store.GroupKVStats{GroupID: gid, Items: int64(4 * sets), Rev: 1}).Error; err != nil {
		t.Fatal(err)
	}
	keys := make([]store.GroupKVKey, sets)
	var members []store.GroupKVItem
	for i := range keys {
		name := fmt.Appendf(nil, "bulk%04d", i)
		keys[i] = store.GroupKVKey{GroupID: gid, Name: name, Type: "set", Items: 4}
		for j := range 4 {
			f := fmt.Appendf(nil, "m%d", j)
			members = append(members, store.GroupKVItem{GroupID: gid, Name: name, Field: f, FieldHash: store.GroupKVFieldHash(f)})
		}
	}
	if err := e.DB.Omit(clause.Associations).CreateInBatches(keys, 500).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.DB.Omit(clause.Associations).CreateInBatches(members, 500).Error; err != nil {
		t.Fatal(err)
	}
}

func (e *gkv7Env) gkv7Dump(t *testing.T, gid int64) groupkv.Dump {
	t.Helper()
	d, err := e.GroupKV.Dump(context.Background(), gid)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func gkv7Same(t *testing.T, a, b groupkv.Dump) bool {
	t.Helper()
	ja, err := json.Marshal(a) //nolint:musttag // test-only dump of the whole value; field names are fine as keys
	if err != nil {
		t.Fatal(err)
	}
	jb, err := json.Marshal(b) //nolint:musttag // test-only dump of the whole value; field names are fine as keys
	if err != nil {
		t.Fatal(err)
	}
	return string(ja) == string(jb)
}
