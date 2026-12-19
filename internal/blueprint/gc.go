package blueprint

import (
	"context"
	"log/slog"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const GCErrorInternal = "internal"

type GCResult struct {
	GroupID int64
	Title   string
	Deleted int
	Error   *string
}

func (s *Service) PreviewGC(ctx context.Context, groupID int64) (int, error) {
	n, err := store.CountGCVersions(ctx, s.o.DB, groupID, s.now().Add(-s.o.GCGrace))
	return int(n), err
}

func (s *Service) RunGC(ctx context.Context, groupID int64) (int, error) {
	cutoff := s.now().Add(-s.o.GCGrace)
	var n int64
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		n, err = store.DeleteGCVersions(ctx, tx, groupID, cutoff)
		return err
	})
	if err != nil {
		return 0, err
	}
	return int(n), nil
}

func (s *Service) PreviewAllGC(ctx context.Context) (groups, versions int, err error) {
	g, v, err := store.CountAllGCVersions(ctx, s.o.DB, s.now().Add(-s.o.GCGrace))
	return int(g), int(v), err
}

func (s *Service) RunAllGC(ctx context.Context) ([]GCResult, error) {
	gs, err := store.ListGCGroups(ctx, s.o.DB, s.now().Add(-s.o.GCGrace))
	if err != nil {
		return nil, err
	}
	out := make([]GCResult, 0, len(gs))
	for _, g := range gs {
		r := GCResult{GroupID: g.ID, Title: g.Title}
		n, err := s.RunGC(ctx, g.ID)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			slog.ErrorContext(ctx, "blueprint version gc failed", "group_id", g.ID, "err", err)
			e := GCErrorInternal
			r.Error = &e
		} else {
			r.Deleted = n
		}
		out = append(out, r)
	}
	return out, nil
}
