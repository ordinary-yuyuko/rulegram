package imagestore

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/jobs"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const (
	cleanupEvery = time.Hour
	unusedGrace  = time.Hour
	cleanupBatch = 500
)

func (s *Store) Job() jobs.Job {
	return jobs.Job{Name: "image-cleanup", Every: cleanupEvery, Run: func(ctx context.Context) error {
		_, _, err := s.Cleanup(ctx)
		return err
	}}
}

func (s *Store) Cleanup(ctx context.Context) (refs, files int, err error) {
	now := s.clock().UTC()
	n, err := store.DeleteExpiredImageRefs(ctx, s.db, now)
	if err != nil {
		return 0, 0, err
	}
	refs = int(n)
	before := now.Add(-unusedGrace)
	for {
		hashes, err := store.UnreferencedImages(ctx, s.db, before, cleanupBatch)
		if err != nil {
			return refs, files, err
		}
		deleted := 0
		for _, h := range hashes {
			n, err := store.DeleteUnreferencedImage(ctx, s.db, h, before)
			if err != nil {
				return refs, files, err
			}
			if n == 0 {
				continue
			}
			deleted++
			if !validHash(h) {
				continue
			}
			if err := os.Remove(s.path(h)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				s.log.Warn("image file not removed", "hash", h, "err", err)
				continue
			}
			files++
		}
		if len(hashes) < cleanupBatch || deleted == 0 {
			break
		}
	}
	s.log.Info("image cleanup", "refs", refs, "files", files)
	return refs, files, nil
}
