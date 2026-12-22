package recordexports_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/recordexports"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/testdb"
)

func TestSubmitStoresRow(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	g := newGroup(t, e.db, -100, "g")
	ids := addRecords(t, e.db, g.ID, 3, "message", "ad")
	addRecords(t, e.db, g.ID, 2, "member_join")
	bp := int64(1000) + g.ID
	since, until := t0.Add(-time.Hour), t0.Add(time.Hour)
	in := recordexports.SubmitInput{
		Query: recordexports.Query{
			Filter: recordexports.Filter{BlueprintID: bp, Event: "message", Labels: []string{"ad"}, Since: &since, Until: &until},
			Limit:  recordexports.Limit{Mode: "newest", N: 2},
		},
		WithImages: true,
		Redaction:  &[]string{"group", "links"},
	}
	var rechecked *store.Group
	ex, err := e.svc.Submit(ctx, g.ID, recordexports.Submitter{ID: 7, Name: "Alice"}, in, func(g *store.Group) error { rechecked = g; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if rechecked == nil || rechecked.ID != g.ID {
		t.Fatalf("recheck got %+v", rechecked)
	}
	if ex.Status != store.RecordExportQueued || ex.Matched != 2 || ex.Ahead == nil || *ex.Ahead != 0 || !ex.CountsTowardLimit || !ex.SubmittedAt.Equal(t0) {
		t.Fatalf("export = %+v", ex)
	}
	row, err := store.GetRecordExport(ctx, e.db, g.ID, ex.ID)
	if err != nil {
		t.Fatal(err)
	}
	if row.MaxRecordID != ids[0]+4 || row.LimitMode != "newest" || row.LimitN != 2 || !row.WithImages || row.SubmittedBy == nil || *row.SubmittedBy != 7 ||
		row.SubmittedByName != "Alice" || row.Redaction == nil || *row.Redaction != `["group","links"]` || row.MatchedCount != 2 || row.Status != store.RecordExportQueued {
		t.Fatalf("row = %+v", row)
	}
	var f map[string]any
	if err := json.Unmarshal([]byte(row.Filter), &f); err != nil {
		t.Fatal(err)
	}
	if len(f) != 5 || f["blueprint_id"] != float64(bp) || f["event"] != "message" || f["since"] != since.Format(time.RFC3339Nano) {
		t.Fatalf("filter = %s", row.Filter)
	}

	ex2, err := e.svc.Submit(ctx, g.ID, recordexports.Submitter{ID: 7}, recordexports.SubmitInput{Query: recordexports.Query{Limit: recordexports.Limit{Mode: "oldest", N: 10}}}, nil)
	if reason(err) != recordexports.ReasonRateLimited {
		t.Fatalf("second submit = %+v, %v", ex2, err)
	}
	setLimit(t, e.svc, -1, "day")
	ex2, err = e.svc.Submit(ctx, g.ID, recordexports.Submitter{ID: 7}, recordexports.SubmitInput{Query: recordexports.Query{Limit: recordexports.Limit{Mode: "oldest", N: 10}}}, nil)
	if err != nil || ex2.Matched != 5 || ex2.Redaction != nil || *ex2.Ahead != 1 {
		t.Fatalf("second submit = %+v, %v", ex2, err)
	}
	row, _ = store.GetRecordExport(ctx, e.db, g.ID, ex2.ID)
	if row.Filter != "{}" || row.Redaction != nil {
		t.Fatalf("empty filter row = %+v", row)
	}
	ex3, err := e.svc.Submit(ctx, g.ID, recordexports.Submitter{ID: 7}, recordexports.SubmitInput{Query: recordexports.Query{Limit: recordexports.Limit{Mode: "all"}}, Redaction: &[]string{}}, nil)
	if err != nil || ex3.Redaction == nil || len(*ex3.Redaction) != 0 {
		t.Fatalf("empty redaction = %+v, %v", ex3, err)
	}
	row, _ = store.GetRecordExport(ctx, e.db, g.ID, ex3.ID)
	if row.Redaction == nil || *row.Redaction != "[]" {
		t.Fatalf("empty redaction row = %+v", row)
	}
}

func countExports(t *testing.T, e env) int64 {
	t.Helper()
	var n int64
	if err := e.db.Model(&store.RecordExport{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSubmitRejections(t *testing.T) {
	ctx := context.Background()

	t.Run("recheck", func(t *testing.T) {
		e := newEnv(t)
		g := newGroup(t, e.db, -100, "g")
		addRecords(t, e.db, g.ID, 1, "message")
		denied := errors.New("denied")
		if _, err := e.svc.Submit(ctx, g.ID, recordexports.Submitter{ID: 7}, all(), func(*store.Group) error { return denied }); !errors.Is(err, denied) {
			t.Fatalf("err = %v", err)
		}
		if countExports(t, e) != 0 {
			t.Fatal("inserted after recheck failed")
		}
	})

	t.Run("bot left", func(t *testing.T) {
		e := newEnv(t)
		g := newGroup(t, e.db, -100, "g")
		addRecords(t, e.db, g.ID, 1, "message")
		if err := e.db.Model(&store.Group{}).Where("id = ?", g.ID).Update("bot_status", store.BotStatusLeft).Error; err != nil {
			t.Fatal(err)
		}
		called := false
		if _, err := e.svc.Submit(ctx, g.ID, recordexports.Submitter{ID: 7}, all(), func(*store.Group) error { called = true; return nil }); !errors.Is(err, recordexports.ErrNotFound) {
			t.Fatalf("err = %v", err)
		}
		if called || countExports(t, e) != 0 {
			t.Fatal("bot not in group but went on")
		}
	})

	t.Run("missing group", func(t *testing.T) {
		e := newEnv(t)
		if _, err := submit(t, e.svc, 9999); !errors.Is(err, recordexports.ErrNotFound) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("no backend", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		svc := newService(db, &clock{t: t0}, nil, "")
		g := newGroup(t, db, -100, "g")
		addRecords(t, db, g.ID, 1, "message")
		if _, err := submit(t, svc, g.ID); reason(err) != recordexports.ReasonExportsDisabled {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("nothing to export", func(t *testing.T) {
		e := newEnv(t)
		g := newGroup(t, e.db, -100, "g")
		addRecords(t, e.db, g.ID, 2, "message")
		in := all()
		in.Filter.Event = "member_join"
		if _, err := e.svc.Submit(ctx, g.ID, recordexports.Submitter{ID: 7}, in, nil); reason(err) != recordexports.ReasonNothingToExport {
			t.Fatalf("err = %v", err)
		}
		empty := newGroup(t, e.db, -200, "e")
		if _, err := submit(t, e.svc, empty.ID); reason(err) != recordexports.ReasonNothingToExport {
			t.Fatalf("empty group err = %v", err)
		}
		if countExports(t, e) != 0 {
			t.Fatal("inserted with nothing to export")
		}
	})

	t.Run("input", func(t *testing.T) {
		e := newEnv(t)
		g := newGroup(t, e.db, -100, "g")
		addRecords(t, e.db, g.ID, 1, "message")
		eleven := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"}
		ten := eleven[:10]
		for _, c := range []struct {
			in    recordexports.SubmitInput
			field string
		}{
			{recordexports.SubmitInput{Query: recordexports.Query{Limit: recordexports.Limit{Mode: "newest"}}}, "limit.n"},
			{recordexports.SubmitInput{Query: recordexports.Query{Limit: recordexports.Limit{Mode: "oldest", N: -1}}}, "limit.n"},
			{recordexports.SubmitInput{Query: recordexports.Query{Limit: recordexports.Limit{Mode: "random", N: 1}}}, "limit.mode"},
			{recordexports.SubmitInput{Query: recordexports.Query{Limit: recordexports.Limit{Mode: "all", N: 3}}}, "limit.n"},
			{recordexports.SubmitInput{Query: recordexports.Query{Limit: recordexports.Limit{Mode: "all"}}, Redaction: &[]string{"group", "phone"}}, "redaction"},
			{recordexports.SubmitInput{Query: recordexports.Query{Limit: recordexports.Limit{Mode: "all"}}, Redaction: &[]string{"names", "names"}}, "redaction"},
			{recordexports.SubmitInput{Query: recordexports.Query{Filter: recordexports.Filter{Labels: eleven}, Limit: recordexports.Limit{Mode: "all"}}}, "filter.labels"},
			{recordexports.SubmitInput{Query: recordexports.Query{Filter: recordexports.Filter{Event: "edit"}, Limit: recordexports.Limit{Mode: "all"}}}, "filter.event"},
		} {
			_, err := e.svc.Submit(ctx, g.ID, recordexports.Submitter{ID: 7}, c.in, nil)
			var oe *recordexports.OpError
			if !errors.As(err, &oe) || oe.Reason != recordexports.ReasonInvalidInput || len(oe.Fields) != 1 || oe.Fields[0].Field != c.field {
				t.Errorf("%+v: %v, want field %s", c.in, err, c.field)
			}
		}
		if countExports(t, e) != 0 {
			t.Fatal("inserted invalid input")
		}
		in := all()
		in.Filter.Labels = ten
		in.Redaction = &[]string{"group", "user_ids", "names", "profiles", "contacts", "links"}
		in.Filter.Event = "message"
		if _, err := e.svc.Submit(ctx, g.ID, recordexports.Submitter{ID: 7}, in, nil); reason(err) != recordexports.ReasonNothingToExport {
			t.Fatalf("valid input with no labelled records: %v", err)
		}
	})
}

func TestSubmitConcurrentLastSlot(t *testing.T) {
	for i := range 20 {
		a, b := testdb.OpenPair(t)
		clk := &clock{t: t0}
		sa, sb := newService(a, clk, &fakeBackend{}, "main"), newService(b, clk, &fakeBackend{}, "main")
		g := newGroup(t, a, -100, "g")
		addRecords(t, a, g.ID, 1, "message")

		var wg sync.WaitGroup
		errs := make([]error, 2)
		for j, svc := range []*recordexports.Service{sa, sb} {
			wg.Go(func() { _, errs[j] = submit(t, svc, g.ID) })
		}
		wg.Wait()
		ok, limited := 0, 0
		for _, err := range errs {
			switch {
			case err == nil:
				ok++
			case reason(err) == recordexports.ReasonRateLimited:
				limited++
			default:
				t.Fatalf("round %d: %v", i, err)
			}
		}
		if ok != 1 || limited != 1 {
			t.Fatalf("round %d: %d succeeded, %d rate limited", i, ok, limited)
		}
	}
}

func TestSubmitRateLimitedResetsAt(t *testing.T) {
	e := newEnv(t)
	g := newGroup(t, e.db, -100, "g")
	addRecords(t, e.db, g.ID, 1, "message")
	mustSubmit(t, e.svc, g.ID)
	_, err := submit(t, e.svc, g.ID)
	var oe *recordexports.OpError
	if !errors.As(err, &oe) || oe.Reason != recordexports.ReasonRateLimited || !oe.ResetsAt.Equal(time.Date(2026, 12, 23, 0, 0, 0, 0, shanghai)) {
		t.Fatalf("err = %+v", oe)
	}
}

func TestQuotaCounting(t *testing.T) {
	for _, c := range []struct {
		period string
		next   time.Time
		before time.Time
	}{
		{"day", time.Date(2026, 12, 22, 16, 0, 0, 0, time.UTC), time.Date(2026, 12, 22, 15, 59, 0, 0, time.UTC)},
		{"week", time.Date(2026, 12, 27, 16, 0, 0, 0, time.UTC), time.Date(2026, 12, 27, 15, 59, 0, 0, time.UTC)},
	} {
		t.Run(c.period, func(t *testing.T) {
			ctx := context.Background()
			e := newEnv(t)
			g := newGroup(t, e.db, -100, "g")
			addRecords(t, e.db, g.ID, 1, "message")
			setLimit(t, e.svc, 1, c.period)

			freeing := []func(id int64){
				func(id int64) {
					if err := e.svc.Cancel(ctx, g.ID, id); err != nil {
						t.Fatal(err)
					}
				},
			}
			for _, r := range []string{store.RecordExportSystem, store.RecordExportEmpty, store.RecordExportUnreadable} {
				freeing = append(freeing, func(id int64) {
					setRow(t, e.db, id, map[string]any{"status": store.RecordExportFailed, "fail_reason": r, "counts_toward_limit": false})
				})
			}
			for i, free := range freeing {
				ex := mustSubmit(t, e.svc, g.ID)
				if _, err := submit(t, e.svc, g.ID); reason(err) != recordexports.ReasonRateLimited {
					t.Fatalf("case %d: second submit %v", i, err)
				}
				free(ex.ID)
			}

			ex := mustSubmit(t, e.svc, g.ID)
			setRow(t, e.db, ex.ID, map[string]any{"status": store.RecordExportFailed, "fail_reason": store.RecordExportTooLarge})
			if _, err := submit(t, e.svc, g.ID); reason(err) != recordexports.ReasonRateLimited {
				t.Fatalf("after too_large: %v", err)
			}

			e.clk.Set(c.before)
			if _, err := submit(t, e.svc, g.ID); reason(err) != recordexports.ReasonRateLimited {
				t.Fatalf("just before the period ends: %v", err)
			}
			e.clk.Set(c.next)
			ex = mustSubmit(t, e.svc, g.ID)
			setRow(t, e.db, ex.ID, map[string]any{"status": store.RecordExportReady, "expires_at": c.next.Add(time.Hour)})
			if err := e.svc.Delete(ctx, g.ID, ex.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := submit(t, e.svc, g.ID); reason(err) != recordexports.ReasonRateLimited {
				t.Fatalf("after deleting early: %v", err)
			}
		})
	}
}

func TestQuotaZeroAndUnlimited(t *testing.T) {
	e := newEnv(t)
	g := newGroup(t, e.db, -100, "g")
	addRecords(t, e.db, g.ID, 1, "message")
	setLimit(t, e.svc, 0, "day")
	if _, err := submit(t, e.svc, g.ID); reason(err) != recordexports.ReasonExportsDisabled {
		t.Fatalf("limit 0: %v", err)
	}
	if countExports(t, e) != 0 {
		t.Fatal("inserted with limit 0")
	}
	setLimit(t, e.svc, -1, "day")
	for range 5 {
		mustSubmit(t, e.svc, g.ID)
	}
	l, err := e.svc.List(context.Background(), g.ID, 1, 20)
	if err != nil || l.Quota.Limit != -1 || l.Quota.Used != 5 {
		t.Fatalf("quota = %+v, %v", l.Quota, err)
	}
}
