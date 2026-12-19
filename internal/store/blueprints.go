package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func GetBlueprintGroupLimit(ctx context.Context, db *gorm.DB) (int, error) {
	s, err := GetSetting(ctx, db, SettingBlueprintGroupLimit)
	if err != nil {
		return 0, translate(err)
	}
	if s == nil {
		return DefaultBlueprintGroupLimit, nil
	}
	n, err := strconv.Atoi(s.Value)
	if err != nil {
		return 0, fmt.Errorf("setting %s: %w", SettingBlueprintGroupLimit, err)
	}
	return n, nil
}

func SetBlueprintGroupLimit(ctx context.Context, tx *gorm.DB, n int, by int64, at time.Time) error {
	return translate(PutSetting(ctx, tx, SettingBlueprintGroupLimit, strconv.Itoa(n), by, at))
}

const DefaultFolderName = "默认"

func EnsureDefaultFolder(ctx context.Context, tx *gorm.DB, groupID, by int64) (*BlueprintFolder, error) {
	f, err := takeOne[BlueprintFolder](ctx, tx, false, "group_id = ? AND is_default = ?", groupID, true)
	if !errors.Is(err, ErrNotFound) {
		return f, err
	}
	if err := tx.WithContext(ctx).Model(&BlueprintFolder{}).Where("group_id = ?", groupID).
		UpdateColumn("position", gorm.Expr("position + 1")).Error; err != nil {
		return nil, translate(err)
	}
	yes := true
	f = &BlueprintFolder{GroupID: groupID, Name: DefaultFolderName, Position: 0, Enabled: true, IsDefault: &yes, CreatedBy: by}
	if err := InsertFolder(ctx, tx, f); err != nil {
		return nil, err
	}
	return f, nil
}

func ListFolders(ctx context.Context, db *gorm.DB, groupID int64) ([]BlueprintFolder, error) {
	var fs []BlueprintFolder
	err := db.WithContext(ctx).Where("group_id = ?", groupID).Order("position").Order("id").Find(&fs).Error
	return fs, translate(err)
}

func GetFolder(ctx context.Context, db *gorm.DB, groupID, id int64) (*BlueprintFolder, error) {
	return takeOne[BlueprintFolder](ctx, db, false, "id = ? AND group_id = ?", id, groupID)
}

func CountFolders(ctx context.Context, db *gorm.DB, groupID int64) (int64, error) {
	var n int64
	err := db.WithContext(ctx).Model(&BlueprintFolder{}).Where("group_id = ?", groupID).Count(&n).Error
	return n, translate(err)
}

func InsertFolder(ctx context.Context, tx *gorm.DB, f *BlueprintFolder) error {
	return translate(tx.WithContext(ctx).Omit(clause.Associations).Create(f).Error)
}

func UpdateFolder(ctx context.Context, tx *gorm.DB, f *BlueprintFolder, fields ...string) error {
	return updateScoped(ctx, tx, f, f.ID, f.GroupID, fields)
}

func DeleteFolder(ctx context.Context, tx *gorm.DB, groupID, id int64) error {
	return deleteWhere(ctx, tx, &BlueprintFolder{}, "id = ? AND group_id = ?", id, groupID)
}

func ListBlueprints(ctx context.Context, db *gorm.DB, groupID int64) ([]Blueprint, error) {
	var bs []Blueprint
	err := db.WithContext(ctx).Where("group_id = ?", groupID).Order("folder_id").Order("position").Order("id").Find(&bs).Error
	return bs, translate(err)
}

func GetBlueprint(ctx context.Context, db *gorm.DB, groupID, id int64) (*Blueprint, error) {
	return takeOne[Blueprint](ctx, db, false, "id = ? AND group_id = ?", id, groupID)
}

func LockBlueprint(ctx context.Context, tx *gorm.DB, groupID, id int64) (*Blueprint, error) {
	return takeOne[Blueprint](ctx, tx, true, "id = ? AND group_id = ?", id, groupID)
}

func CountBlueprints(ctx context.Context, db *gorm.DB, groupID int64) (int64, error) {
	var n int64
	err := db.WithContext(ctx).Model(&Blueprint{}).Where("group_id = ?", groupID).Count(&n).Error
	return n, translate(err)
}

func InsertBlueprint(ctx context.Context, tx *gorm.DB, b *Blueprint) error {
	return translate(tx.WithContext(ctx).Omit(clause.Associations).Create(b).Error)
}

func UpdateBlueprintFields(ctx context.Context, tx *gorm.DB, groupID, id int64, cols map[string]any) error {
	if len(cols) == 0 {
		return nil
	}
	res := tx.WithContext(ctx).Model(&Blueprint{}).Where("id = ? AND group_id = ?", id, groupID).Updates(cols)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func DeleteBlueprint(ctx context.Context, tx *gorm.DB, groupID, id int64) error {
	return deleteWhere(ctx, tx, &Blueprint{}, "id = ? AND group_id = ?", id, groupID)
}

func MaxPositionInFolder(ctx context.Context, db *gorm.DB, groupID, folderID int64) (int, error) {
	var p *int
	err := db.WithContext(ctx).Model(&Blueprint{}).Where("group_id = ? AND folder_id = ?", groupID, folderID).
		Select("MAX(position)").Scan(&p).Error
	if err != nil {
		return 0, translate(err)
	}
	if p == nil {
		return -1, nil
	}
	return *p, nil
}

func InsertVersion(ctx context.Context, tx *gorm.DB, v *BlueprintVersion) error {
	return translate(tx.WithContext(ctx).Omit(clause.Associations).Create(v).Error)
}

func GetVersion(ctx context.Context, db *gorm.DB, groupID, blueprintID int64, version int) (*BlueprintVersion, error) {
	return takeOne[BlueprintVersion](ctx, db, false, "blueprint_id = ? AND version = ? AND group_id = ?", blueprintID, version, groupID)
}

func GetVersionByID(ctx context.Context, db *gorm.DB, groupID, id int64) (*BlueprintVersion, error) {
	return takeOne[BlueprintVersion](ctx, db, false, "id = ? AND group_id = ?", id, groupID)
}

func ListVersions(ctx context.Context, db *gorm.DB, groupID, blueprintID int64, beforeVersion, limit int) ([]BlueprintVersion, error) {
	q := db.WithContext(ctx).Where("blueprint_id = ? AND group_id = ?", blueprintID, groupID)
	if beforeVersion > 0 {
		q = q.Where("version < ?", beforeVersion)
	}
	var vs []BlueprintVersion
	err := q.Order("version DESC").Limit(limit).Find(&vs).Error
	return vs, translate(err)
}

func MarkReplaced(ctx context.Context, tx *gorm.DB, groupID, blueprintID int64, version int, at time.Time) error {
	res := tx.WithContext(ctx).Model(&BlueprintVersion{}).
		Where("blueprint_id = ? AND version = ? AND group_id = ?", blueprintID, version, groupID).
		UpdateColumn("replaced_at", at)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func updateScoped(ctx context.Context, tx *gorm.DB, model any, id, groupID int64, fields []string) error {
	if len(fields) == 0 {
		return nil
	}
	cols := make([]any, 0, len(fields)-1)
	for _, f := range fields[1:] {
		cols = append(cols, f)
	}
	res := tx.WithContext(ctx).Model(model).Omit(clause.Associations).Where("id = ? AND group_id = ?", id, groupID).
		Select(fields[0], cols...).Updates(model)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
