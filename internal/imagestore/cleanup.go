package imagestore

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/madousho-ai/madoumaki/internal/jobs"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/store"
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
	marks, err := store.DeleteExpiredOversizeMarks(ctx, s.db, now)
	if err != nil {
		return refs, 0, err
	}
	before := now.Add(-unusedGrace)
	for {
		keys, err := store.UnheldImages(ctx, s.db, before, cleanupBatch)
		if err != nil {
			return refs, files, err
		}
		deleted := 0
		for _, key := range keys {
			n, removed, err := s.cleanupOne(ctx, key, before)
			if err != nil {
				return refs, files, err
			}
			if n == 0 {
				continue
			}
			deleted++
			if removed {
				files++
			}
		}
		if len(keys) < cleanupBatch || deleted == 0 {
			break
		}
	}
	s.log.InfoContext(ctx, "image cleanup", "refs", refs, "files", files, "marks", marks)
	return refs, files, nil
}

// The file is moved aside before the row is deleted, not removed after: otherwise a Put (possibly in
// another worker process sharing the volume) that re-inserts the row between the DELETE and the
// remove sees the file still there, returns, and is left with a row and refs but no file. With the
// file moved aside, a Put after the DELETE finds it missing and writes it again; if the DELETE
// matched nothing (a Put refreshed put_at or a strong ref appeared), the file is moved back.
func (s *Store) cleanupOne(ctx context.Context, key string, before time.Time) (n int64, removed bool, err error) {
	if !material.ValidImageKey(key) {
		n, err = store.DeletePoolImage(ctx, s.db, key, before, true)
		return n, false, err
	}
	p := s.path(key)
	tomb := ""
	if f, cerr := os.CreateTemp(filepath.Dir(p), ".del-"+key+"-*"); cerr == nil {
		tomb = f.Name()
		f.Close()
		if rerr := os.Rename(p, tomb); rerr != nil {
			os.Remove(tomb)
			tomb = ""
			if !errors.Is(rerr, fs.ErrNotExist) {
				s.log.WarnContext(ctx, "image file not removed", "key", key, "err", rerr)
				return 0, false, nil
			}
		}
	} else if !errors.Is(cerr, fs.ErrNotExist) {
		s.log.WarnContext(ctx, "image file not removed", "key", key, "err", cerr)
		return 0, false, nil
	}
	if s.beforeRowDelete != nil {
		s.beforeRowDelete(key)
	}
	n, err = store.DeletePoolImage(ctx, s.db, key, before, true)
	if s.afterRowDelete != nil && err == nil {
		s.afterRowDelete(key)
	}
	if tomb == "" {
		return n, err == nil && n > 0, err
	}
	if err != nil || n == 0 {
		// Same key means same image, so overwriting a file a concurrent Put just wrote is harmless.
		if rerr := os.Rename(tomb, p); rerr != nil {
			s.log.WarnContext(ctx, "image file not restored", "key", key, "err", rerr)
		}
		return n, false, err
	}
	if rerr := os.Remove(tomb); rerr != nil {
		s.log.WarnContext(ctx, "image file not removed", "key", key, "err", rerr)
		return n, false, nil
	}
	return n, true, nil
}
