//go:build integration

package app_test

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func (e *m8bEnv) listPage(t *testing.T, c *http.Client, gid int64, q url.Values) plPageJSON {
	t.Helper()
	r := e.call(t, c, http.MethodGet, "/api/groups/"+gcIDs(gid)+"/records?"+q.Encode(), nil)
	r.want(t, "listExecutionRecords", http.StatusOK)
	var p plPageJSON
	mustJSON(t, r.body, &p)
	return p
}

func TestMS8US6(t *testing.T) {
	e := m8bStart(t, -1008600, nil)
	now := time.Now().UTC()
	bp, v1 := e.blueprintIn(t, e.gid, "del")
	e.save(t, bp, 1, lgRecordOnly("m8us6-v2"))
	v2 := e.versionID(t, bp, 2)

	t.Run("AS1 b-http#12 群管理员按 ID 删两条", func(t *testing.T) {
		ids := e.records(t, e.gid, bp, v2, 5, now, "pick")
		r := e.deleteRecords(t, e.admin, e.gid, map[string]any{"ids": ids[:2]})
		r.want(t, "delete ids", http.StatusOK)
		var d m8bDeleted
		mustJSON(t, r.body, &d)
		if d.Deleted != 2 || d.Remaining != 0 {
			t.Fatalf("deleted %+v", d)
		}
		for _, it := range e.listPage(t, e.admin, e.gid, url.Values{"label": {"pick"}}).Items {
			if it.ID == ids[0] || it.ID == ids[1] {
				t.Fatalf("record %d still listed", it.ID)
			}
		}
		if e.count(t, &store.ExecutionRecordLabel{}, "record_id IN ?", ids[:2]) != 0 || e.count(t, &store.ImageRef{}, "record_id IN ?", ids[:2]) != 0 {
			t.Fatal("labels or image refs left")
		}
	})

	t.Run("AS2 AS3 b-http#13 按筛选循环删，期间写入的新记录留着", func(t *testing.T) {
		e.records(t, e.gid, bp, v1, 700, now, "bulk")
		e.records(t, e.gid, bp, v2, 20, now, "keep")
		first := e.listPage(t, e.owner, e.gid, url.Values{"label": {"bulk"}, "limit": {"1"}})
		if first.Total != 700 || len(first.Items) != 1 {
			t.Fatalf("total %d", first.Total)
		}
		body := map[string]any{"filter": map[string]any{"labels": []string{"bulk"}}, "max_id": first.Items[0].ID}
		total, calls := 0, 0
		var late []int64
		for {
			r := e.deleteRecords(t, e.owner, e.gid, body)
			r.want(t, "delete filter", http.StatusOK)
			var d m8bDeleted
			mustJSON(t, r.body, &d)
			total += d.Deleted
			calls++
			if calls == 1 {
				if d.Deleted != 500 || d.Remaining != 200 {
					t.Fatalf("first call %+v", d)
				}
				late = e.records(t, e.gid, bp, v1, 5, now, "bulk")
			}
			if d.Remaining == 0 || calls > 10 {
				break
			}
		}
		if total != 700 || calls != 2 {
			t.Fatalf("deleted %d in %d calls", total, calls)
		}
		if e.count(t, &store.ExecutionRecord{}, "id IN ?", late) != 5 || e.count(t, &store.ExecutionRecordLabel{}, "label = ?", "keep") != 20 {
			t.Fatal("late or unmatched records deleted")
		}
	})

	t.Run("AS4 b-http#14 不在群管理名单里的人被拒", func(t *testing.T) {
		ids := e.records(t, e.gid, bp, v2, 1, now, "")
		e.deleteRecords(t, e.plain, e.gid, map[string]any{"ids": ids}).want(t, "plain", http.StatusNotFound)
		if e.count(t, &store.ExecutionRecord{}, "id IN ?", ids) != 1 {
			t.Fatal("deleted by plain user")
		}
	})

	t.Run("AS5 删完以后旧版本还在", func(t *testing.T) {
		if vs := e.versionsOf(t, bp); fmt.Sprint(vs) != "[1 2]" {
			t.Fatalf("versions %v", vs)
		}
	})

	t.Run("AS6 b-http#15 别的群的 ID 略过", func(t *testing.T) {
		other := e.newGroup(t, -1008601)
		ob, ov := e.blueprintIn(t, other, "o")
		theirs := e.records(t, other, ob, ov, 1, now, "")
		e.deleteRecords(t, e.owner, e.gid, map[string]any{"ids": theirs}).want(t, "delete other's", http.StatusOK)
		if e.count(t, &store.ExecutionRecord{}, "id IN ?", theirs) != 1 {
			t.Fatal("other group's record deleted")
		}
	})

	t.Run("b-http 校验", func(t *testing.T) {
		many := make([]int64, 101)
		for i := range many {
			many[i] = int64(i + 1)
		}
		e.deleteRecords(t, e.owner, e.gid, map[string]any{"ids": []int64{1}, "filter": map[string]any{}, "max_id": 1}).wantField(t, "both", "body.filter", "not_applicable")
		e.deleteRecords(t, e.owner, e.gid, map[string]any{}).wantField(t, "neither", "body.ids", "required")
		e.deleteRecords(t, e.owner, e.gid, map[string]any{"ids": many}).want(t, "101", http.StatusUnprocessableEntity)
		e.deleteRecords(t, e.owner, e.gid, map[string]any{"filter": map[string]any{}}).wantField(t, "no max_id", "body.max_id", "required")
		e.deleteRecords(t, e.owner, e.gid, map[string]any{"filter": map[string]any{"event": "nope"}, "max_id": 5}).want(t, "bad event", http.StatusUnprocessableEntity)
	})
}
