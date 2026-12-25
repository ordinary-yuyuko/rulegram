package recordexports

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/exportpack"
	"github.com/madousho-ai/madoumaki/internal/jobs"
	"github.com/madousho-ai/madoumaki/internal/store"
)

var (
	renewEvery      = 20 * time.Second
	leaseFor        = 90 * time.Second
	giveUpAfter     = 60 * time.Second
	attemptLimit    = 2 * time.Hour
	putRetries      = 2
	shutdownTimeout = 10 * time.Second

	build        = exportpack.Build
	afterPut     func(s *Service, id int64) bool
	renewStopped func(s *Service) bool
)

var (
	errLeaseLost      = errors.New("recordexports: lease lost")
	errRowGone        = errors.New("recordexports: export no longer running in this batch")
	errAttemptTooLong = errors.New("recordexports: attempt took too long")
	errNoBackend      = errors.New("recordexports: storage backend of the export is not configured")
)

func (s *Service) Jobs() []jobs.Job {
	return []jobs.Job{
		{Name: "record-export-batch", Every: s.o.ScheduleEvery, Run: s.RunBatch},
		{Name: "record-export-clean", Every: s.o.CleanEvery, Run: s.Clean},
	}
}

func newOwner() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

type job struct {
	row      store.RecordExport
	in       exportpack.Input
	ctx      context.Context
	cancel   context.CancelCauseFunc
	progress atomic.Int64
	done     atomic.Bool
}

func (s *Service) RunBatch(ctx context.Context) error {
	ok, err := store.HasExportWork(ctx, s.o.DB)
	if err != nil || !ok {
		return err
	}
	now := s.o.Clock()
	var (
		lease    store.ExportLease
		acquired bool
		batch    []*job
	)
	err = s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		l, ok, err := store.AcquireExportLease(ctx, tx, s.owner, now, now.Add(leaseFor))
		if err != nil || !ok {
			return err
		}
		acquired, lease = true, l
		release := func(ended *time.Time) error {
			_, err := store.ReleaseExportLease(ctx, tx, s.owner, l.Generation, ended)
			return err
		}
		if l.TookOver {
			if err := store.RequeueAbandonedExports(ctx, tx, now); err != nil {
				return err
			}
			return release(&now)
		}
		set, err := settingsIn(ctx, tx)
		if err != nil {
			return err
		}
		gap := time.Duration(set.BatchGapMinutes) * time.Minute
		if !inWindow(now, set.WindowStart, set.WindowEnd, s.o.Location) || (l.LastBatchEndedAt != nil && now.Before(l.LastBatchEndedAt.Add(gap))) {
			return release(nil)
		}
		backendID, _, ok := s.o.Backends.Current()
		if !ok {
			return release(nil)
		}
		batch, err = s.claim(ctx, tx, l.Generation, now, backendID, set)
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return release(nil)
		}
		return nil
	})
	if acquired {
		s.cleanTempDir()
	}
	if err != nil || len(batch) == 0 {
		return err
	}
	s.o.Log.InfoContext(ctx, "record export batch started", "generation", lease.Generation, "exports", len(batch))
	return s.runBatch(ctx, lease.Generation, batch)
}

func (s *Service) claim(ctx context.Context, tx *gorm.DB, gen int64, now time.Time, backendID string, set Settings) ([]*job, error) {
	rows, err := store.ListQueuedExports(ctx, tx, set.Concurrency)
	if err != nil {
		return nil, err
	}
	var out []*job
	for _, r := range rows {
		g, err := store.GetGroup(ctx, tx, r.GroupID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		if g == nil || g.BotStatus != store.BotStatusPresent {
			if _, err := store.CancelRecordExport(ctx, tx, r.GroupID, r.ID, now); err != nil {
				return nil, err
			}
			continue
		}
		token := r.ObjectToken
		if token == "" {
			token = newOwner()
		}
		n, err := store.StartRecordExport(ctx, tx, r.ID, gen, now, backendID, token)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			continue
		}
		r.AttemptNo++
		if r.BackendID == "" {
			r.BackendID = backendID
		}
		r.ObjectToken = token
		var f Filter
		if err := json.Unmarshal([]byte(r.Filter), &f); err != nil {
			return nil, fmt.Errorf("recordexports: decode filter of export %d: %w", r.ID, err)
		}
		var redaction *[]string
		if r.Redaction != nil {
			var opts []string
			if err := json.Unmarshal([]byte(*r.Redaction), &opts); err != nil {
				return nil, fmt.Errorf("recordexports: decode redaction of export %d: %w", r.ID, err)
			}
			redaction = &opts
		}
		out = append(out, &job{row: r, in: exportpack.Input{
			ExportID: r.ID, Attempt: r.AttemptNo, Group: *g, Filter: f.store(), MaxRecordID: r.MaxRecordID,
			LimitMode: r.LimitMode, LimitN: r.LimitN, WithImages: r.WithImages, Redaction: redaction,
			SubmittedAt: r.SubmittedAt, MaxBytes: set.MaxBytes, TempDir: s.o.TempDir,
		}})
	}
	return out, nil
}

// 这时别的进程都不该在打包，留下的只会把磁盘占满。只删我们自己文件名格式的，因为这个目录可能和别的程序共用（比如 /tmp）
func (s *Service) cleanTempDir() {
	es, err := os.ReadDir(s.o.TempDir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			s.o.Log.Warn("record export temp dir unreadable", "err", err)
		}
		return
	}
	for _, e := range es {
		if !e.IsDir() && exportpack.IsTempFile(e.Name()) {
			if err := os.Remove(filepath.Join(s.o.TempDir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				s.o.Log.Warn("record export temp file not removed", "file", e.Name(), "err", err)
			}
		}
	}
}

func (s *Service) runBatch(ctx context.Context, gen int64, batch []*job) error {
	batchCtx, cancelBatch := context.WithCancelCause(ctx)
	defer cancelBatch(nil)
	var died atomic.Bool
	var wg sync.WaitGroup
	for _, j := range batch {
		j.ctx, j.cancel = context.WithCancelCause(batchCtx) //nolint:fatcontext // each job gets its own child of batchCtx, nothing nests across iterations
		wg.Go(func() {
			defer j.done.Store(true)
			defer j.cancel(nil)
			if s.runJob(ctx, gen, j) {
				died.Store(true)
			}
		})
	}
	stop := make(chan struct{})
	renewed := make(chan struct{})
	go func() {
		defer close(renewed)
		s.renewLoop(batchCtx, cancelBatch, gen, batch, stop)
	}()
	wg.Wait()
	close(stop)
	<-renewed
	if died.Load() {
		return nil
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	ended := s.o.Clock()
	_, err := store.ReleaseExportLease(wctx, s.o.DB, s.owner, gen, &ended)
	return err
}

func (s *Service) renewLoop(ctx context.Context, cancelBatch context.CancelCauseFunc, gen int64, batch []*job, stop <-chan struct{}) {
	t := time.NewTicker(renewEvery)
	defer t.Stop()
	lastOK := s.o.Clock()
	for {
		select {
		case <-stop:
			return
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if renewStopped != nil && renewStopped(s) {
			continue
		}
		now := s.o.Clock()
		n, err := store.RenewExportLease(ctx, s.o.DB, s.owner, gen, now.Add(leaseFor))
		switch {
		case err == nil && n == 0:
			s.o.Log.WarnContext(ctx, "record export lease taken over", "generation", gen)
			cancelBatch(errLeaseLost)
			return
		case err == nil:
			lastOK = now
		case now.Sub(lastOK) >= giveUpAfter:
			s.o.Log.WarnContext(ctx, "record export lease not renewed, stopping the batch", "generation", gen, "err", err)
			cancelBatch(errLeaseLost)
			return
		}
		for _, j := range batch {
			if j.done.Load() {
				continue
			}
			n, err := store.SetExportProgress(ctx, s.o.DB, j.row.ID, gen, j.progress.Load())
			if err == nil && n == 0 {
				j.cancel(errRowGone)
			}
		}
	}
}

func (s *Service) removeTemp(j *job) {
	matches, _ := filepath.Glob(filepath.Join(s.o.TempDir, exportpack.TempBase(j.row.ID, j.row.AttemptNo)+".*"))
	for _, m := range matches {
		_ = os.Remove(m)
	}
}

func (s *Service) runJob(parent context.Context, gen int64, j *job) (died bool) {
	started := time.Now()
	defer s.removeTemp(j)
	ctx, cancel := context.WithTimeoutCause(j.ctx, attemptLimit, errAttemptTooLong)
	defer cancel()
	wctx, wcancel := context.WithTimeout(context.WithoutCancel(parent), shutdownTimeout)
	defer wcancel()
	log := s.o.Log.With("export_id", j.row.ID, "group_id", j.row.GroupID)

	art, err := build(ctx, exportpack.Deps{DB: s.o.DB, Images: s.o.Images, Clock: s.o.Clock}, j.in, func(p exportpack.Progress) {
		j.progress.Store(int64(p.Records))
	})
	if err != nil {
		s.finishErr(parent, ctx, wctx, gen, j, err, started)
		return false
	}
	defer os.Remove(art.Path)
	b, ok := s.o.Backends.Get(j.row.BackendID)
	if !ok {
		s.finishErr(parent, ctx, wctx, gen, j, errNoBackend, started)
		return false
	}
	key := fmt.Sprintf("%s/%d.zip", j.row.ObjectToken, j.row.AttemptNo)
	for try := 0; try <= putRetries; try++ {
		var f *os.File
		if f, err = os.Open(art.Path); err != nil {
			break
		}
		err = b.Put(ctx, key, f, art.Size)
		_ = f.Close()
		if err == nil || ctx.Err() != nil {
			break
		}
	}
	if err != nil {
		s.finishErr(parent, ctx, wctx, gen, j, err, started)
		return false
	}
	if afterPut != nil && afterPut(s, j.row.ID) {
		return true
	}
	if ctx.Err() != nil {
		s.finishErr(parent, ctx, wctx, gen, j, ctx.Err(), started)
		return false
	}
	set, err := settingsIn(wctx, s.o.DB)
	if err != nil {
		s.finishErr(parent, ctx, wctx, gen, j, err, started)
		return false
	}
	now := s.o.Clock()
	res := store.ExportResult{Attempt: j.row.AttemptNo, Records: int64(art.Records), SkippedRecords: int64(art.SkippedRecords),
		Images: int64(art.Images), SkippedImages: int64(art.SkippedImages), SizeBytes: art.Size,
		ExpiresAt: now.Add(time.Duration(set.TTLDays) * 24 * time.Hour)}
	n, err := store.MarkExportReady(wctx, s.o.DB, j.row.ID, gen, res, now)
	if err != nil {
		r, rerr := store.GetRecordExport(wctx, s.o.DB, j.row.GroupID, j.row.ID)
		if rerr == nil && r.Status == store.RecordExportReady && r.PublishedAttempt == j.row.AttemptNo {
			log.InfoContext(parent, "record export ready", "duration", time.Since(started), "records", art.Records, "size", art.Size)
			return false
		}
		s.finishErr(parent, ctx, wctx, gen, j, err, started)
		return false
	}
	if n == 0 {
		// 不要在这里删对象：这一行已经被接手或撤销，可能属于别的尝试了。对象由清理任务按行上的信息删
		log.InfoContext(parent, "record export no longer ours", "duration", time.Since(started))
		return false
	}
	log.InfoContext(parent, "record export ready", "duration", time.Since(started), "records", art.Records, "size", art.Size)
	return false
}

func (s *Service) finishErr(parent, ctx, wctx context.Context, gen int64, j *job, err error, started time.Time) {
	log := s.o.Log.With("export_id", j.row.ID, "group_id", j.row.GroupID, "duration", time.Since(started))
	now := s.o.Clock()
	reason := ""
	switch {
	case errors.Is(err, exportpack.ErrTooLarge):
		reason = store.RecordExportTooLarge
	case errors.Is(err, exportpack.ErrEmpty):
		reason = store.RecordExportEmpty
	case errors.Is(err, exportpack.ErrUnreadable):
		reason = store.RecordExportUnreadable
	}
	if reason != "" {
		if _, err := store.MarkExportFailed(wctx, s.o.DB, j.row.ID, gen, reason, now); err != nil {
			log.WarnContext(parent, "record export not marked failed", "err", err)
			return
		}
		log.InfoContext(parent, "record export failed", "reason", reason)
		return
	}
	cause := context.Cause(ctx)
	switch {
	case parent.Err() != nil:
		if _, err := store.RequeueExport(wctx, s.o.DB, j.row.ID, gen, now, false); err != nil {
			log.WarnContext(parent, "record export not requeued on shutdown", "err", err)
		}
		log.InfoContext(parent, "record export requeued on shutdown")
	case errors.Is(cause, errRowGone), errors.Is(cause, errLeaseLost):
		log.InfoContext(parent, "record export stopped", "cause", cause)
	default:
		if errors.Is(cause, errAttemptTooLong) {
			err = cause
		}
		if _, rerr := store.RequeueExport(wctx, s.o.DB, j.row.ID, gen, now, true); rerr != nil {
			log.WarnContext(parent, "record export not requeued", "err", rerr)
		}
		log.WarnContext(parent, "record export attempt failed", "err", err)
	}
}
