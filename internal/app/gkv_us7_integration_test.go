//go:build integration

package app_test

import (
	"bytes"
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/retention"
	"github.com/madousho-ai/madoumaki/internal/store"
)

func TestGroupKVUS7(t *testing.T) {
	ctx := context.Background()
	e := gkv7Start(t, -100971)
	dee := gkvUser(42, "Dee")

	t.Run("1 left group purged, root settings kept", func(t *testing.T) {
		const chat = int64(-100972)
		gid := e.m8.newGroup(t, chat)
		e.gkvMust(t, gid, "SET a 1", true)
		e.gkvMust(t, gid, "SADD s x", true)
		e.gkvMust(t, gid, "HSET h f v", true)
		limit, rate, burst := 300, 4, 6
		if err := store.SetGroupKVSettings(ctx, e.DB, gid, &limit, &rate, &burst, true); err != nil {
			t.Fatal(err)
		}
		e.m8.kick(t, chat, gid, 2*time.Hour)
		e.m8.sweep(t)
		if k, m, s := e.gkv7Rows(t, gid); k != 0 || m != 0 || s != 0 {
			t.Fatalf("left keys %d members %d stats %d", k, m, s)
		}
		g := dbGroupByID(t, e.plEnv, gid)
		if g.PurgedAt == nil || g.KVItemLimit == nil || *g.KVItemLimit != limit || g.KVRate == nil || *g.KVRate != rate ||
			g.KVBurst == nil || *g.KVBurst != burst || !g.KVDisabled {
			t.Fatalf("group after purge %+v", g)
		}
	})

	t.Run("2 a 4000 item purge leaves other groups alone", func(t *testing.T) {
		const chat = int64(-100973)
		gid := e.m8.newGroup(t, chat)
		e.gkv7Fill(t, gid, 1000)
		e.m8.kick(t, chat, gid, 2*time.Hour)
		var wg sync.WaitGroup
		stop := make(chan struct{})
		errs := make(chan error, 1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if _, err := e.gkvExec(t, e.GroupKV, e.gid, "INCR us7:busy", true); err != nil {
					errs <- err
					return
				}
			}
		}()
		err := e.Retention.Sweep(ctx)
		close(stop)
		wg.Wait()
		if err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-errs:
			t.Fatalf("other group: %v", err)
		default:
		}
		if k, m, s := e.gkv7Rows(t, gid); k != 0 || m != 0 || s != 0 {
			t.Fatalf("left keys %d members %d stats %d", k, m, s)
		}
		if v := e.gkvMust(t, e.gid, "EXISTS us7:busy", false).Fields["value"]; v != true {
			t.Fatalf("other group key %v", v)
		}
	})

	t.Run("3 record retention leaves the store alone", func(t *testing.T) {
		const chat = int64(-100974)
		gid := e.m8.newGroup(t, chat)
		e.gkvMust(t, gid, "SET keep 1", true)
		e.gkvMust(t, gid, "SADD keepset a", true)
		before := e.gkv7Dump(t, gid)
		bp, vid := e.m8.blueprintIn(t, gid, "us7")
		e.m8.records(t, gid, bp, vid, 5, time.Now().UTC(), "")
		if err := e.Retention.SetException(ctx, gid, retention.Limits{Records: 1, Days: retention.Unlimited}); err != nil {
			t.Fatal(err)
		}
		e.m8.sweep(t)
		if n := e.m8.count(t, &store.ExecutionRecord{}, "group_id = ?", gid); n != 1 {
			t.Fatalf("records %d", n)
		}
		if !gkv7Same(t, e.gkv7Dump(t, gid), before) {
			t.Fatal("group kv changed by record retention")
		}
	})

	t.Run("4 commands #28 blueprint file carries the command, not the data", func(t *testing.T) {
		e.gkvMust(t, e.gid, "SET us7:who value-of-a", true)
		id, _ := e.only(t, gkvChain("kv_read", "GET us7:who", false))
		r := e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/blueprints/"+gcIDs(id)+"/file", nil)
		r.want(t, "exportBlueprint", http.StatusOK)
		if !bytes.Contains(r.body, []byte(`"key":"us7:who"`)) || !bytes.Contains(r.body, []byte(`"op":"get"`)) || !bytes.Contains(r.body, []byte(`"max_wait":10`)) {
			t.Fatalf("file lacks command or max_wait: %s", r.body)
		}
		if bytes.Contains(r.body, []byte("value-of-a")) {
			t.Fatalf("file carries data: %s", r.body)
		}
		var file struct {
			Blueprints []struct {
				Graph map[string]any `json:"graph"`
			} `json:"blueprints"`
		}
		mustJSON(t, r.body, &file)
		if len(file.Blueprints) != 1 {
			t.Fatalf("file %s", r.body)
		}
		const chatB = int64(-100975)
		gidB := e.addGroup(t, chatB, models.ChatTypeSupergroup, plainUserID)
		e.gkvMust(t, gidB, "SET us7:who value-of-b", true)
		activeA := e.active
		e.gkvAs(gidB, e.plain, chatB, func() {
			e.active = nil
			e.only(t, file.Blueprints[0].Graph)
			d := e.gkvRun(t, dee, 1)[0]
			if st := gkvStep(t, d.Trace, "k"); st.KV == nil || st.KV.Result == nil || st.KV.Result.Value != "value-of-b" {
				t.Fatalf("imported blueprint read %+v", st.KV)
			}
		})
		e.active = activeA
	})

	t.Run("6 migration keeps the data", func(t *testing.T) {
		const (
			oldChat = int64(-4976)
			newChat = int64(-1004976)
		)
		gid := e.addGroup(t, oldChat, models.ChatTypeGroup, groupOwnerID, groupAdminID)
		e.gkvMust(t, gid, "INCR n", true)
		e.gkvMust(t, gid, "SADD s a", true)
		before := e.gkv7Dump(t, gid)
		e.TG.Migrate(oldChat, newChat, false)
		eventually(t, "migrated chat id", func() bool {
			g := dbGroupByID(t, e.plEnv, gid)
			return g != nil && g.ChatID == newChat
		})
		if !gkv7Same(t, e.gkv7Dump(t, gid), before) {
			t.Fatal("data changed by migration")
		}
		if v := e.gkvMust(t, gid, "INCR n", true).Fields["value"]; v != int64(2) {
			t.Fatalf("INCR after migration %v", v)
		}
	})

	t.Run("runtime #44 expiry sweep", func(t *testing.T) {
		const chat = int64(-100977)
		gid := e.m8.newGroup(t, chat)
		e.gkvMust(t, gid, "SET gone v EX 60", true)
		e.gkvMust(t, gid, "SET stay v", true)
		e.clk.Add(61 * time.Second)
		if err := e.GroupKV.SweepExpired(ctx); err != nil {
			t.Fatal(err)
		}
		if k, _, _ := e.gkv7Rows(t, gid); k != 1 {
			t.Fatalf("keys %d", k)
		}
	})

	t.Run("retention sweep runs the expiry pass", func(t *testing.T) {
		const chat = int64(-100978)
		gid := e.m8.newGroup(t, chat)
		e.gkvMust(t, gid, "SET gone v EX 60", true)
		e.clk.Add(61 * time.Second)
		e.m8.sweep(t)
		if k, _, _ := e.gkv7Rows(t, gid); k != 0 {
			t.Fatalf("keys %d", k)
		}
	})
}
