package recordexports

import (
	"context"
	"fmt"
	"time"

	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	cleanBatch     = 200
	lateUploadWait = 24 * time.Hour
	historyKept    = 90 * 24 * time.Hour
)

func (s *Service) Clean(ctx context.Context) error {
	now := s.o.Clock()
	if err := store.RevokeOrphanExports(ctx, s.o.DB, now); err != nil {
		return err
	}
	if err := store.ExpireRecordExports(ctx, s.o.DB, now, cleanBatch); err != nil {
		return err
	}
	rows, err := store.ListExportsToClean(ctx, s.o.DB, now, cleanBatch)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.cleanRow(ctx, r, now)
	}
	return store.DeleteClosedExports(ctx, s.o.DB, now.Add(-historyKept), cleanBatch)
}

func (s *Service) cleanRow(ctx context.Context, r store.RecordExport, now time.Time) {
	log := s.o.Log.With("export_id", r.ID, "group_id", r.GroupID)
	if r.AttemptNo > 0 && r.BackendID != "" {
		b, ok := s.o.Backends.Get(r.BackendID)
		if !ok {
			log.WarnContext(ctx, "record export backend not configured, files kept", "backend", r.BackendID)
			return
		}
		for a := 1; a <= r.AttemptNo; a++ {
			if r.Status == store.RecordExportReady && a == r.PublishedAttempt {
				continue
			}
			if err := b.Delete(ctx, fmt.Sprintf("%s/%d.zip", r.ObjectToken, a)); err != nil {
				log.WarnContext(ctx, "record export object not deleted", "attempt", a, "err", err)
				return
			}
		}
	}
	var due *time.Time
	// 看起来删两遍是多余的：失去租约的旧进程不知道自己被接手了，可能在这一次删除之后才把文件传完，
	// 所以尝试结束不满 24 小时就在满 24 小时的时候再删一遍
	if r.AttemptEndedAt != nil && now.Before(r.AttemptEndedAt.Add(lateUploadWait)) {
		t := r.AttemptEndedAt.Add(lateUploadWait)
		due = &t
	}
	if _, err := store.SetExportCleanup(ctx, s.o.DB, r.ID, r.AttemptNo, due); err != nil {
		log.WarnContext(ctx, "record export cleanup time not updated", "err", err)
	}
}
