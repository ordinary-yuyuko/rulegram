//go:build integration

package app_test

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type m8bUsageJSON struct {
	RetentionDays *int    `json:"retention_days"`
	RetainedFrom  *string `json:"retained_from"`
}

func (e *m8bEnv) usageAt(t *testing.T, at time.Time) int64 {
	t.Helper()
	r := store.UsageRecord{At: at.UTC(), GroupID: e.gid, LLMUpstreamKind: store.LLMUpstreamKindPlatform, LLMUpstreamID: e.jev,
		RequestedModel: "jev-latest", KeyType: "platform", Outcome: store.OutcomeOK, Source: "blueprint", DurationMS: 1}
	if err := store.InsertUsageRecord(context.Background(), e.DB, &r); err != nil {
		t.Fatal(err)
	}
	return r.ID
}

func (e *m8bEnv) usageExists(t *testing.T, id int64) bool {
	t.Helper()
	return e.count(t, &store.UsageRecord{}, "id = ?", id) == 1
}

func (e *m8bEnv) usagePage(t *testing.T, c *http.Client, path string) m8bUsageJSON {
	t.Helper()
	today := e.clk.Now().UTC()
	q := url.Values{"from": {today.AddDate(0, 0, -30).Format(time.DateOnly)}, "to": {today.Format(time.DateOnly)}}
	r := e.call(t, c, http.MethodGet, path+"?"+q.Encode(), nil)
	r.want(t, path, http.StatusOK)
	var u m8bUsageJSON
	mustJSON(t, r.body, &u)
	return u
}

func TestMS8US7(t *testing.T) {
	e := m8bStart(t, -1008700, nil)
	day := func(n int) time.Time { return e.clk.Now().Add(-time.Duration(n) * 24 * time.Hour) }

	t.Run("AS1 默认 92 天：91 天前的还在", func(t *testing.T) {
		id := e.usageAt(t, day(91))
		e.sweep(t)
		if !e.usageExists(t, id) {
			t.Fatal("91-day-old usage deleted")
		}
	})

	t.Run("AS5 b-http#16 用量页带保留天数", func(t *testing.T) {
		for _, p := range []struct {
			c    *http.Client
			path string
		}{{e.owner, "/api/groups/" + gcIDs(e.gid) + "/usage"}, {e.root, "/api/root/usage"}} {
			u := e.usagePage(t, p.c, p.path)
			want := e.clk.Now().UTC().AddDate(0, 0, -92).Format(time.DateOnly)
			if !m8bEq(u.RetentionDays, 92) || u.RetainedFrom == nil || *u.RetainedFrom != want {
				t.Fatalf("%s: %+v, want retained_from %s", p.path, u, want)
			}
		}
		today := e.clk.Now().UTC()
		q := url.Values{"from": {today.AddDate(0, 0, -100).Format(time.DateOnly)}, "to": {today.Format(time.DateOnly)}}
		e.call(t, e.root, http.MethodGet, "/api/root/usage?"+q.Encode(), nil).want(t, "span over 92 days", http.StatusUnprocessableEntity)
	})

	t.Run("AS2 改成 40 天", func(t *testing.T) {
		d39, d41, d43 := e.usageAt(t, day(39)), e.usageAt(t, day(41)), e.usageAt(t, day(43))
		e.setSettings(t, m8bP(10000), m8bP(90), m8bP(40)).want(t, "usage 40", http.StatusOK)
		e.sweep(t)
		if !e.usageExists(t, d39) || !e.usageExists(t, d41) || e.usageExists(t, d43) {
			t.Fatalf("39 %v 41 %v 43 %v", e.usageExists(t, d39), e.usageExists(t, d41), e.usageExists(t, d43))
		}
	})

	t.Run("AS3 填 30：422", func(t *testing.T) {
		e.setSettings(t, m8bP(10000), m8bP(90), m8bP(30)).wantField(t, "usage 30", "body.usage_days", "out_of_range")
	})

	t.Run("AS4 不限：一条不删；用量页两个字段都是 null", func(t *testing.T) {
		e.setSettings(t, m8bP(10000), m8bP(90), nil).want(t, "usage null", http.StatusOK)
		id := e.usageAt(t, day(3000))
		e.sweep(t)
		if !e.usageExists(t, id) {
			t.Fatal("deleted under unlimited")
		}
		for _, p := range []string{"/api/groups/" + gcIDs(e.gid) + "/usage", "/api/root/usage"} {
			c := e.root
			if u := e.usagePage(t, c, p); u.RetentionDays != nil || u.RetainedFrom != nil {
				t.Fatalf("%s: %+v", p, u)
			}
		}
	})

	t.Run("AS6 群主调 setRetentionSettings：404", func(t *testing.T) {
		e.call(t, e.owner, http.MethodPut, "/api/root/retention-settings", map[string]any{"records": 1, "days": 1, "usage_days": 40}).want(t, "owner", http.StatusNotFound)
	})

	t.Run("AS7 SC-007 按月的额度清扫前后一样", func(t *testing.T) {
		ctx := context.Background()
		e.m7Quota(t, e.jev, "calls", "month", 1000)
		now := e.clk.Now().UTC()
		monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		e.usageAt(t, monthStart.Add(time.Minute))
		e.usageAt(t, now.Add(-time.Minute))
		e.usageAt(t, day(60))
		e.setSettings(t, m8bP(10000), m8bP(90), m8bP(35)).want(t, "usage 35", http.StatusOK)
		before, err := e.LLMUpstreams.QuotaStatus(ctx, e.gid)
		if err != nil {
			t.Fatal(err)
		}
		e.sweep(t)
		after, err := e.LLMUpstreams.QuotaStatus(ctx, e.gid)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(before, after) || len(after) == 0 {
			t.Fatalf("quota before %+v after %+v", before, after)
		}
	})
}
