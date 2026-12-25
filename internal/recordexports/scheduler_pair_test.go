package recordexports_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/recordexports"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
)

func TestSchedulersOneGenerationAtATime(t *testing.T) {
	a, b := testdb.OpenPair(t)
	clk := &clock{t: t0}
	backend := newSchedBackend()
	backend.delay = 20 * time.Millisecond
	sa, sb := newSchedService(t, a, clk, backend, t.TempDir()), newSchedService(t, b, clk, backend, t.TempDir())
	configure(t, sa, func(c *recordexports.Settings) { c.Concurrency, c.BatchGapMinutes = 2, 0 })
	g := newGroup(t, a, -100, "g")
	addRecords(t, a, g.ID, 1, "message")
	for range 8 {
		mustSubmit(t, sa, g.ID)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	var bad atomic.Value
	for _, svc := range []*recordexports.Service{sa, sb} {
		wg.Go(func() {
			tick := time.NewTicker(time.Millisecond)
			defer tick.Stop()
			for ctx.Err() == nil {
				if err := svc.RunBatch(ctx); err != nil && ctx.Err() == nil {
					bad.Store(err.Error())
				}
				select {
				case <-tick.C:
				case <-ctx.Done():
				}
			}
		})
	}
	wg.Go(func() {
		tick := time.NewTicker(2 * time.Millisecond)
		defer tick.Stop()
		for ctx.Err() == nil {
			var gens []int64
			if err := a.Model(&store.RecordExport{}).Where("status = ?", store.RecordExportRunning).Distinct().Pluck("generation", &gens).Error; err == nil && len(gens) > 1 {
				bad.Store("running rows from generations " + time.Now().String())
			}
			select {
			case <-tick.C:
			case <-ctx.Done():
			}
		}
	})
	waitFor(t, "all ready", func() bool {
		var n int64
		a.Model(&store.RecordExport{}).Where("status = ?", store.RecordExportReady).Count(&n)
		return n == 8 || bad.Load() != nil
	})
	cancel()
	wg.Wait()
	if v := bad.Load(); v != nil {
		t.Fatal(v)
	}
}

func TestTakeoverBlocksOldPublisher(t *testing.T) {
	recordexports.SetTiming(t, 10*time.Millisecond, time.Hour, time.Hour)
	a, b := testdb.OpenPair(t)
	clk := &clock{t: t0}
	backend := newSchedBackend()
	sa, sb := newSchedService(t, a, clk, backend, t.TempDir()), newSchedService(t, b, clk, backend, t.TempDir())
	configure(t, sa, nil)
	g := newGroup(t, a, -100, "g")
	addRecords(t, a, g.ID, 1, "message")
	ex := mustSubmit(t, sa, g.ID)
	waiting := mustSubmit(t, sa, g.ID)
	setRow(t, a, waiting.ID, map[string]any{"status": store.RecordExportCanceled})

	recordexports.SetRenewStopped(t, func(s *recordexports.Service) bool { return s == sa })
	inPut, release := make(chan struct{}), make(chan struct{})
	recordexports.SetAfterPut(t, func(s *recordexports.Service, _ int64) bool {
		if s == sa {
			close(inPut)
			<-release
		}
		return false
	})
	done := goRunBatch(sa)
	<-inPut
	setRow(t, a, waiting.ID, map[string]any{"status": store.RecordExportQueued})
	clk.Set(t0.Add(91 * time.Second))
	runBatch(t, sb)
	r := row(t, a, ex.ID)
	if r.Status != store.RecordExportQueued || r.FailureCount != 1 {
		t.Fatalf("after takeover = %+v", r)
	}
	if w := row(t, a, waiting.ID); w.Status != store.RecordExportQueued {
		t.Fatalf("takeover round opened a batch: %+v", w)
	}
	if sc := scheduler(t, a); sc.LeaseUntil != nil || !sc.LastBatchEndedAt.Equal(clk.Now()) {
		t.Fatalf("scheduler = %+v", sc)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if r := row(t, a, ex.ID); r.Status != store.RecordExportQueued || r.PublishedAttempt != 0 || r.FailureCount != 1 {
		t.Fatalf("old process published: %+v", r)
	}
}

func TestCancelRacesBatch(t *testing.T) {
	for i := range 20 {
		a, b := testdb.OpenPair(t)
		clk := &clock{t: t0}
		backend := newSchedBackend()
		sa, sb := newSchedService(t, a, clk, backend, t.TempDir()), newSchedService(t, b, clk, backend, t.TempDir())
		configure(t, sa, nil)
		g := newGroup(t, a, -100, "g")
		addRecords(t, a, g.ID, 1, "message")
		ex := mustSubmit(t, sa, g.ID)

		var wg sync.WaitGroup
		var cancelErr, batchErr error
		wg.Go(func() { batchErr = sa.RunBatch(context.Background()) })
		wg.Go(func() { cancelErr = sb.Cancel(context.Background(), g.ID, ex.ID) })
		wg.Wait()
		if batchErr != nil {
			t.Fatal(batchErr)
		}
		r := row(t, a, ex.ID)
		switch {
		case cancelErr == nil:
			if r.Status != store.RecordExportCanceled || r.AttemptNo != 0 || backend.putCount() != 0 {
				t.Fatalf("round %d: canceled but packed: %+v", i, r)
			}
		case errors.Is(cancelErr, recordexports.ErrNotQueued):
			if r.AttemptNo != 1 || r.Status != store.RecordExportReady {
				t.Fatalf("round %d: not queued but not packed: %+v", i, r)
			}
		default:
			t.Fatalf("round %d: cancel = %v", i, cancelErr)
		}
	}
}
