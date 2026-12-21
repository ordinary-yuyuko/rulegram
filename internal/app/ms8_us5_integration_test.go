//go:build integration

package app_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func TestMS8US5(t *testing.T) {
	e := m8bStart(t, -1008500, nil)
	now := time.Now().UTC()
	unl := (*int)(nil)

	t.Run("b-http#1 没设过时的有效值", func(t *testing.T) {
		for _, c := range []*http.Client{e.owner, e.admin} {
			r := e.groupRetention(t, c, e.gid)
			if !m8bEq(r.Effective.Records, 10000) || !m8bEq(r.Effective.Days, 90) || !m8bEq(r.Cap.Records, 10000) || !m8bEq(r.Cap.Days, 90) ||
				r.CapCustom || r.Own.Records != nil || r.Own.Days != nil {
				t.Fatalf("retention %+v", r)
			}
		}
	})

	t.Run("b-http#11 allowed_actions", func(t *testing.T) {
		var owner, admin struct {
			AllowedActions []string `json:"allowed_actions"`
		}
		mustJSON(t, e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid), nil).body, &owner)
		mustJSON(t, e.call(t, e.admin, http.MethodGet, "/api/groups/"+gcIDs(e.gid), nil).body, &admin)
		if !slices.Contains(owner.AllowedActions, "group.records.delete") || !slices.Contains(owner.AllowedActions, "group.retention.manage") ||
			!slices.Contains(admin.AllowedActions, "group.records.delete") || slices.Contains(admin.AllowedActions, "group.retention.manage") {
			t.Fatalf("owner %v admin %v", owner.AllowedActions, admin.AllowedActions)
		}
	})

	t.Run("AS1 条数上限 100：留最新的 100 条，旧版本被版本 GC 收走", func(t *testing.T) {
		bp, _ := e.only(t, lgRecordOnly("m8us5"))
		e.push(models.Message{Text: "real run"})
		real := e.WaitRecords(t, e.gid, 1, plWait)
		v2 := real[0].VersionID
		old := e.records(t, e.gid, bp, v2, 49, now, "old")
		e.save(t, bp, 2, lgRecordOnly("m8us5-v3"))
		e.records(t, e.gid, bp, e.versionID(t, bp, 3), 100, now, "new")
		e.setCap(t, e.gid, m8bP(100), unl)
		if vs := e.versionsOf(t, bp); fmt.Sprint(vs) != "[1 2 3]" {
			t.Fatalf("versions before %v", vs)
		}
		e.sweep(t)
		if n := e.recordCount(t, e.gid); n != 100 {
			t.Fatalf("records %d", n)
		}
		gone := append([]int64{real[0].ID}, old...)
		if e.count(t, &store.ExecutionRecord{}, "id IN ?", gone) != 0 ||
			e.count(t, &store.ExecutionRecordLabel{}, "record_id IN ?", gone) != 0 ||
			e.count(t, &store.ImageRef{}, "record_id IN ?", gone) != 0 {
			t.Fatal("old records or their labels / image refs left")
		}
		if e.count(t, &store.ExecutionRecordLabel{}, "group_id = ?", e.gid) != 100 {
			t.Fatal("labels of kept records gone")
		}
		if vs := e.versionsOf(t, bp); fmt.Sprint(vs) != "[3]" {
			t.Fatalf("versions after %v", vs)
		}
	})

	t.Run("AS2 AS3 天数上限 1：两天前的记录和动作日志没了", func(t *testing.T) {
		gid := e.newGroup(t, -1008502)
		bp, vid := e.blueprintIn(t, gid, "d")
		olds := e.records(t, gid, bp, vid, 10, now, "")
		e.records(t, gid, bp, vid, 10, now, "")
		e.setCreatedAt(t, &store.ExecutionRecord{}, olds, e.clk.Now().Add(-48*time.Hour))
		e.logs(t, gid, 7, e.clk.Now().Add(-48*time.Hour))
		e.logs(t, gid, 5, e.clk.Now())
		e.setCap(t, gid, unl, m8bP(1))
		e.sweep(t)
		if e.recordCount(t, gid) != 10 || e.count(t, &store.ActionLog{}, "group_id = ?", gid) != 5 {
			t.Fatalf("records %d logs %d", e.recordCount(t, gid), e.count(t, &store.ActionLog{}, "group_id = ?", gid))
		}
	})

	t.Run("AS3 动作日志按条数上限各自删", func(t *testing.T) {
		gid := e.newGroup(t, -1008503)
		bp, vid := e.blueprintIn(t, gid, "l")
		e.records(t, gid, bp, vid, 30, now, "")
		e.logs(t, gid, 50, now)
		e.setCap(t, gid, m8bP(20), unl)
		e.sweep(t)
		if e.recordCount(t, gid) != 20 || e.count(t, &store.ActionLog{}, "group_id = ?", gid) != 20 {
			t.Fatal("not trimmed to 20 each")
		}
	})

	t.Run("AS4 b-http#2 #4 群主设的不能比上限宽", func(t *testing.T) {
		gid := e.newGroup(t, -1008504)
		r := e.setOwn(t, e.owner, gid, m8bP(200), unl)
		r.want(t, "setGroupRetention 200", http.StatusOK)
		var got m8bGroupRetention
		mustJSON(t, r.body, &got)
		if !m8bEq(got.Own.Records, 200) || !m8bEq(got.Effective.Records, 200) || !m8bEq(got.Effective.Days, 90) || got.Own.Days != nil {
			t.Fatalf("after own 200: %+v", got)
		}
		e.setCap(t, gid, m8bP(500), unl)
		e.setOwn(t, e.owner, gid, m8bP(1000), unl).wantField(t, "own 1000", "body.records", "out_of_range")
		e.setOwn(t, e.owner, gid, m8bP(200), unl).want(t, "own 200", http.StatusOK)
		e.setOwn(t, e.owner, gid, m8bP(0), unl).wantField(t, "own 0", "body.records", "out_of_range")
		e.call(t, e.owner, http.MethodPut, "/api/groups/"+gcIDs(gid)+"/retention", map[string]any{"records": 5}).want(t, "own missing days", http.StatusUnprocessableEntity)
	})

	t.Run("AS5 b-http#5 Root 调严以后受限", func(t *testing.T) {
		gid := e.newGroup(t, -1008505)
		bp, vid := e.blueprintIn(t, gid, "c")
		e.records(t, gid, bp, vid, 250, now, "")
		e.setOwn(t, e.owner, gid, m8bP(200), unl).want(t, "own 200", http.StatusOK)
		e.setCap(t, gid, m8bP(100), unl)
		e.sweep(t)
		if n := e.recordCount(t, gid); n != 100 {
			t.Fatalf("records %d", n)
		}
		r := e.groupRetention(t, e.owner, gid)
		if !m8bEq(r.Effective.Records, 100) || !m8bEq(r.Own.Records, 200) || !r.Capped.Records || !r.CapCustom {
			t.Fatalf("retention %+v", r)
		}
	})

	t.Run("AS6 都是不限：一条不删", func(t *testing.T) {
		gid := e.newGroup(t, -1008506)
		bp, vid := e.blueprintIn(t, gid, "u")
		olds := e.records(t, gid, bp, vid, 30, now, "")
		e.setCreatedAt(t, &store.ExecutionRecord{}, olds, e.clk.Now().Add(-5000*24*time.Hour))
		e.setCap(t, gid, unl, unl)
		e.sweep(t)
		if e.recordCount(t, gid) != 30 {
			t.Fatal("deleted under unlimited")
		}
	})

	t.Run("AS7 b-http#3 群管理员不能设", func(t *testing.T) {
		e.setOwn(t, e.admin, e.gid, m8bP(50), unl).want(t, "admin set", http.StatusForbidden)
		e.setOwn(t, e.plain, e.gid, m8bP(50), unl).want(t, "plain set", http.StatusNotFound)
		e.groupRetention(t, e.admin, e.gid)
	})

	t.Run("AS8 b-http#6 撤例外以后按默认值和群主设的更严的删", func(t *testing.T) {
		gid := e.newGroup(t, -1008508)
		bp, vid := e.blueprintIn(t, gid, "x")
		e.records(t, gid, bp, vid, 60, now, "")
		e.setCap(t, gid, unl, unl)
		e.setOwn(t, e.owner, gid, m8bP(40), unl).want(t, "own 40", http.StatusOK)
		r := e.call(t, e.root, http.MethodDelete, "/api/root/groups/"+gcIDs(gid)+"/retention-cap", nil)
		r.want(t, "deleteGroupRetentionCap", http.StatusOK)
		var got m8bGroupRetention
		mustJSON(t, r.body, &got)
		if got.CapCustom || !m8bEq(got.Cap.Records, 10000) || !m8bEq(got.Effective.Records, 40) {
			t.Fatalf("after delete %+v", got)
		}
		e.call(t, e.root, http.MethodDelete, "/api/root/groups/"+gcIDs(gid)+"/retention-cap", nil).want(t, "delete again", http.StatusOK)
		e.sweep(t)
		if e.recordCount(t, gid) != 40 {
			t.Fatalf("records %d", e.recordCount(t, gid))
		}
		e.call(t, e.root, http.MethodDelete, "/api/root/groups/999999/retention-cap", nil).want(t, "missing group", http.StatusNotFound)
	})

	t.Run("AS9 第二次 Job 不扫", func(t *testing.T) {
		ctx := context.Background()
		e.Valkey.Del(ctx, kv.RetentionSweepKey())
		j := e.Retention.Job()
		if err := j.Run(ctx); err != nil {
			t.Fatal(err)
		}
		gid := e.newGroup(t, -1008509)
		bp, vid := e.blueprintIn(t, gid, "j")
		e.records(t, gid, bp, vid, 10, now, "")
		e.setCap(t, gid, m8bP(5), unl)
		if err := j.Run(ctx); err != nil {
			t.Fatal(err)
		}
		if e.recordCount(t, gid) != 10 {
			t.Fatal("second run swept")
		}
		ttl, err := e.Valkey.TTL(ctx, kv.RetentionSweepKey()).Result()
		if err != nil || ttl <= 0 || ttl > 9*time.Minute {
			t.Fatalf("ttl %v %v", ttl, err)
		}
		e.Valkey.Del(ctx, kv.RetentionSweepKey())
	})

	t.Run("AS10 一轮只删 10000 条，别的群照常", func(t *testing.T) {
		big := e.newGroup(t, -1008510)
		small := e.newGroup(t, -1008511)
		bb, bv := e.blueprintIn(t, big, "big")
		sb, sv := e.blueprintIn(t, small, "small")
		e.records(t, big, bb, bv, 10050, now, "")
		e.records(t, small, sb, sv, 30, now, "")
		e.setCap(t, big, m8bP(25), unl)
		e.setCap(t, small, m8bP(10), unl)
		e.sweep(t)
		if n := e.recordCount(t, big); n != 50 {
			t.Fatalf("big left %d", n)
		}
		if n := e.recordCount(t, small); n != 10 {
			t.Fatalf("small left %d", n)
		}
		e.sweep(t)
		if n := e.recordCount(t, big); n != 25 {
			t.Fatalf("big after second round %d", n)
		}
	})

	t.Run("b-http#7 #8 #9 #10 实例设置", func(t *testing.T) {
		for _, p := range []struct{ m, path string }{
			{http.MethodGet, "/api/root/retention-settings"},
			{http.MethodPut, "/api/root/retention-settings"},
			{http.MethodPut, "/api/root/groups/" + gcIDs(e.gid) + "/retention-cap"},
			{http.MethodDelete, "/api/root/groups/" + gcIDs(e.gid) + "/retention-cap"},
		} {
			e.call(t, e.owner, p.m, p.path, map[string]any{"records": nil, "days": nil, "usage_days": nil}).want(t, "owner "+p.path, http.StatusNotFound)
		}
		e.setSettings(t, m8bP(10000), m8bP(90), m8bP(30)).wantField(t, "usage 30", "body.usage_days", "out_of_range")
		e.setSettings(t, m8bP(10000), m8bP(90), m8bP(35)).want(t, "usage 35", http.StatusOK)
		e.setSettings(t, m8bP(10000), m8bP(90), nil).want(t, "usage null", http.StatusOK)
		e.call(t, e.root, http.MethodPut, "/api/root/retention-settings", map[string]any{"records": 1, "days": 1}).want(t, "missing key", http.StatusUnprocessableEntity)
		e.setSettings(t, m8bP(0), m8bP(90), nil).wantField(t, "records 0", "body.records", "out_of_range")

		e.setSettings(t, m8bP(7777), nil, m8bP(400)).want(t, "set", http.StatusOK)
		r := e.call(t, e.root, http.MethodGet, "/api/root/retention-settings", nil)
		r.want(t, "getRetentionSettings", http.StatusOK)
		var got m8bSettings
		mustJSON(t, r.body, &got)
		if !m8bEq(got.Records, 7777) || got.Days != nil || !m8bEq(got.UsageDays, 400) {
			t.Fatalf("settings %+v", got)
		}
		other := e.newGroup(t, -1008512)
		if c := e.groupRetention(t, e.owner, other); !m8bEq(c.Cap.Records, 7777) || c.Cap.Days != nil || c.CapCustom {
			t.Fatalf("other cap %+v", c)
		}
		e.setSettings(t, m8bP(10000), m8bP(90), m8bP(92)).want(t, "restore", http.StatusOK)
	})

	t.Run("b-http#17 群这边看不到别的群的例外", func(t *testing.T) {
		secret := e.newGroup(t, -1008513)
		e.setCap(t, secret, m8bP(4242424), m8bP(3271))
		for _, path := range []string{"/api/groups/" + gcIDs(e.gid) + "/retention", "/api/groups/" + gcIDs(e.gid), "/api/groups"} {
			body := string(e.call(t, e.owner, http.MethodGet, path, nil).body)
			if strings.Contains(body, ":4242424") || strings.Contains(body, ":3271") {
				t.Fatalf("%s leaks: %s", path, body)
			}
		}
	})
}
