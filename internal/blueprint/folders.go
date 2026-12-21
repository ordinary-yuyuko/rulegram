package blueprint

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type FolderPatch struct {
	Name    *string
	Enabled *bool
}

type LayoutFolder struct {
	ID           int64
	BlueprintIDs []int64
}

func (s *Service) folderView(ctx context.Context, groupID, id int64) (*FolderView, error) {
	f, err := store.GetFolder(ctx, s.o.DB, groupID, id)
	if err != nil {
		return nil, err
	}
	bs, err := store.ListBlueprints(ctx, s.o.DB, groupID)
	if err != nil {
		return nil, err
	}
	v := &FolderView{ID: f.ID, Name: f.Name, Enabled: f.Enabled, IsDefault: f.IsDefault != nil && *f.IsDefault, Blueprints: []Item{}}
	for _, b := range bs {
		if b.FolderID == f.ID {
			v.Blueprints = append(v.Blueprints, item(b))
		}
	}
	return v, nil
}

func (s *Service) CreateFolder(ctx context.Context, groupID, by int64, name string) (*FolderView, error) {
	if code := ValidName(name); code != "" {
		return nil, invalid("name", code)
	}
	var id int64
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := store.LockGroupByID(ctx, tx, groupID); err != nil {
			return err
		}
		if _, err := store.EnsureDefaultFolder(ctx, tx, groupID, by); err != nil {
			return err
		}
		fs, err := store.ListFolders(ctx, tx, groupID)
		if err != nil {
			return err
		}
		if len(fs) >= MaxFolders {
			return &OpError{Reason: ReasonLimitReached, Msg: fmt.Sprintf("folder limit is %d", MaxFolders)}
		}
		pos := 0
		for _, f := range fs {
			if f.Position >= pos {
				pos = f.Position + 1
			}
		}
		now := s.now()
		f := store.BlueprintFolder{
			GroupID: groupID, Name: name, Position: pos, Enabled: true, CreatedBy: by, CreatedAt: now, UpdatedAt: now,
		}
		if err := store.InsertFolder(ctx, tx, &f); err != nil {
			return err
		}
		id = f.ID
		return nil
	})
	if err != nil {
		return nil, nameTaken(err)
	}
	return s.folderView(ctx, groupID, id)
}

func (s *Service) UpdateFolder(ctx context.Context, groupID, id int64, p FolderPatch) (*FolderView, error) {
	if p.Name != nil {
		if code := ValidName(*p.Name); code != "" {
			return nil, invalid("name", code)
		}
	}
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		f, err := store.GetFolder(ctx, tx, groupID, id)
		if err != nil {
			return err
		}
		fields := []string{"updated_at"}
		f.UpdatedAt = s.now()
		if p.Name != nil {
			f.Name = *p.Name
			fields = append(fields, "name")
		}
		if p.Enabled != nil {
			f.Enabled = *p.Enabled
			fields = append(fields, "enabled")
		}
		return store.UpdateFolder(ctx, tx, f, fields...)
	})
	if err != nil {
		return nil, nameTaken(err)
	}
	return s.folderView(ctx, groupID, id)
}

func (s *Service) DeleteFolder(ctx context.Context, groupID, id int64) error {
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := store.LockGroupByID(ctx, tx, groupID); err != nil {
			return err
		}
		f, err := store.GetFolder(ctx, tx, groupID, id)
		if err != nil {
			return err
		}
		if f.IsDefault != nil && *f.IsDefault {
			return &OpError{Reason: ReasonFolderIsDefault}
		}
		var ids []int64
		if err := tx.WithContext(ctx).Model(&store.Blueprint{}).Where("group_id = ? AND folder_id = ?", groupID, id).Order("id").Pluck("id", &ids).Error; err != nil {
			return err
		}
		for _, bid := range ids {
			if err := s.deleteTx(ctx, tx, groupID, bid); err != nil {
				return err
			}
		}
		return store.DeleteFolder(ctx, tx, groupID, id)
	})
}

func (s *Service) SetLayout(ctx context.Context, groupID int64, layout []LayoutFolder) (*LayoutView, error) {
	seenF := map[int64]bool{}
	seenB := map[int64]bool{}
	for _, lf := range layout {
		if seenF[lf.ID] {
			return nil, invalid("folders", "duplicate")
		}
		seenF[lf.ID] = true
		for _, bid := range lf.BlueprintIDs {
			if seenB[bid] {
				return nil, invalid("blueprint_ids", "duplicate")
			}
			seenB[bid] = true
		}
	}
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := store.LockGroupByID(ctx, tx, groupID); err != nil {
			return err
		}
		fs, err := store.ListFolders(ctx, tx, groupID)
		if err != nil {
			return err
		}
		bs, err := store.ListBlueprints(ctx, tx, groupID)
		if err != nil {
			return err
		}
		if len(fs) != len(seenF) || len(bs) != len(seenB) {
			return &OpError{Reason: ReasonLayoutChanged}
		}
		folders := map[int64]store.BlueprintFolder{}
		for _, f := range fs {
			if !seenF[f.ID] {
				return &OpError{Reason: ReasonLayoutChanged}
			}
			folders[f.ID] = f
		}
		bps := map[int64]store.Blueprint{}
		for _, b := range bs {
			if !seenB[b.ID] {
				return &OpError{Reason: ReasonLayoutChanged}
			}
			bps[b.ID] = b
		}
		for fi, lf := range layout {
			f := folders[lf.ID]
			if f.Position != fi {
				f.Position = fi
				if err := store.UpdateFolder(ctx, tx, &f, "position"); err != nil {
					return err
				}
			}
			for bi, bid := range lf.BlueprintIDs {
				b := bps[bid]
				if b.FolderID == lf.ID && b.Position == bi {
					continue
				}
				if err := store.UpdateBlueprintFields(ctx, tx, groupID, bid, map[string]any{"folder_id": lf.ID, "position": bi}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Layout(ctx, groupID, 0)
}
