//go:build integration

package app_test

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/store"
)

func (e *gkvEnv) gkvUsed(t *testing.T, gid int64) int64 {
	t.Helper()
	st, err := e.GroupKV.Status(context.Background(), gid)
	if err != nil {
		t.Fatal(err)
	}
	return st.Used
}

func TestGroupKVUS3(t *testing.T) {
	e := gkvStart(t, -100971)
	ctx := context.Background()
	dee := gkvUser(42, "Dee")
	e.gkvLimits(t, e.gid, gkvItems(2))
	e.gkvMust(t, e.gid, "SET a 1", true)
	e.gkvMust(t, e.gid, "SADD s m", true)

	t.Run("1 a new key when full", func(t *testing.T) {
		e.only(t, gkvBranch("kv_write", "SET c {{ src.sender.id }}", "kvdb1.full"))
		d := e.gkvRun(t, dee, 1)[0]
		st := gkvStep(t, d.Trace, "k")
		if st.Status != records.StatusOK || st.KV.Result == nil || !st.KV.Result.Full || !slices.Equal(d.Labels, []string{"yes"}) {
			t.Fatalf("step %+v kv %+v labels %v", st, st.KV.Result, d.Labels)
		}
		if r := e.gkvMust(t, e.gid, "EXISTS c", false); r.Fields["value"] != false {
			t.Fatalf("c written: %+v", r)
		}
		if st, err := e.GroupKV.Status(ctx, e.gid); err != nil || !st.Full || st.Used != 2 {
			t.Fatalf("status %+v %v", st, err)
		}
	})

	t.Run("2 existing keys still change", func(t *testing.T) {
		for _, line := range []string{"SET a 5", "INCR a", "EXPIRE a 600", "SADD s m", "DEL a"} {
			if r := e.gkvWrite(t, line); r.Full {
				t.Fatalf("%s: full", line)
			}
		}
		if v := e.gkvMust(t, e.gid, "EXISTS a", false).Fields["value"]; v != false {
			t.Fatalf("a after DEL: %v", v)
		}
		e.gkvMust(t, e.gid, "SET a 1", true)
	})

	t.Run("3 growing writes are skipped", func(t *testing.T) {
		for _, line := range []string{"INCR n", "SADD s m2", "HSET h f v"} {
			r := e.gkvWrite(t, line)
			if !r.Full || r.Value != 0.0 {
				t.Fatalf("%s: %+v", line, r)
			}
		}
		for _, line := range []string{"EXISTS n", "SISMEMBER s m2", "EXISTS h"} {
			if v := e.gkvMust(t, e.gid, line, false).Fields["value"]; v != false {
				t.Fatalf("%s = %v", line, v)
			}
		}
	})

	t.Run("7 limit below what is used", func(t *testing.T) {
		e.gkvLimits(t, e.gid, gkvItems(1))
		if r := e.gkvWrite(t, "INCR a"); r.Full || r.Value != 2.0 {
			t.Fatalf("INCR a %+v", r)
		}
		if v := e.gkvMust(t, e.gid, "GET a", false).Fields["value"]; v != "2" {
			t.Fatalf("a = %v", v)
		}
		if r := e.gkvWrite(t, "SET z 1"); !r.Full {
			t.Fatalf("SET z %+v", r)
		}
		if r := e.gkvWrite(t, "DEL a"); r.Full || r.Value != 1.0 {
			t.Fatalf("DEL a %+v", r)
		}
		if r := e.gkvWrite(t, "SET z 1"); !r.Full {
			t.Fatalf("SET z after DEL %+v", r)
		}
	})

	t.Run("6 expired keys free their room", func(t *testing.T) {
		chat := int64(-100972)
		gid := e.addGroup(t, chat, models.ChatTypeSupergroup, plainUserID)
		e.gkvAs(gid, e.plain, chat, func() {
			e.active = nil
			e.gkvLimits(t, gid, gkvItems(2))
			e.gkvMust(t, gid, "SET x 1", true)
			e.gkvMust(t, gid, "SET t 1 EX 60", true)
			if r := e.gkvWrite(t, "SET y 1"); !r.Full {
				t.Fatalf("before expiry %+v", r)
			}
			e.clk.Add(61 * time.Second)
			if v := e.gkvMust(t, gid, "EXISTS t", false).Fields["value"]; v != false {
				t.Fatalf("t after expiry: %v", v)
			}
			if u := e.gkvUsed(t, gid); u != 1 {
				t.Fatalf("used %d", u)
			}
			if r := e.gkvWrite(t, "SET y 1"); r.Full {
				t.Fatalf("after expiry %+v", r)
			}
		})
	})

	t.Run("5 a set counts its members", func(t *testing.T) {
		chat := int64(-100973)
		gid := e.addGroup(t, chat, models.ChatTypeSupergroup, plainUserID)
		for i := range 100 {
			e.gkvMust(t, gid, "SADD big m"+strconv.Itoa(i), true)
		}
		if u := e.gkvUsed(t, gid); u != 100 {
			t.Fatalf("used %d", u)
		}
		k, err := store.GetGroupKVKey(ctx, e.DB, gid, []byte("big"))
		if err != nil || k.Items != 100 {
			t.Fatalf("key row %+v %v", k, err)
		}
	})

	t.Run("4 and 8 default limit and unlimited", func(t *testing.T) {
		chat := int64(-100974)
		gid := e.addGroup(t, chat, models.ChatTypeSupergroup, plainUserID)
		for i := range 2000 {
			e.gkvMust(t, gid, "SET k"+strconv.Itoa(i)+" 1", true)
		}
		e.gkvAs(gid, e.plain, chat, func() {
			e.active = nil
			if r := e.gkvWrite(t, "SET k2000 1"); !r.Full {
				t.Fatalf("2001st %+v", r)
			}
			e.gkvLimits(t, gid, gkvItems(groupkv.Unlimited))
			if r := e.gkvWrite(t, "SET k2000 1"); r.Full {
				t.Fatalf("unlimited %+v", r)
			}
			if u := e.gkvUsed(t, gid); u != 2001 {
				t.Fatalf("used %d", u)
			}
			for _, c := range []struct{ line, name string }{
				{"SET {{ src.sender.name }} 1", strings.Repeat("k", 257)},
				{"SET v {{ src.sender.name }}", strings.Repeat("v", 4097)},
			} {
				id, _ := e.only(t, gkvChain("kv_write", c.line, true))
				tr := e.gkvFail(t, id, gkvUser(42, c.name))
				if st := gkvStep(t, tr, "k"); st.Status != records.StatusFailed || st.Error == nil || *st.Error != (records.StepError{Category: "group_kv", Reason: groupkv.ReasonTooLarge}) {
					t.Fatalf("%s: %+v", c.line, st)
				}
			}
		})
	})
}
