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
	res := tx.WithContext(ctx).Model(&Blueprint{}).Where("id = ? AND group_id = ?", id, groupID).UpdateColumns(cols)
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

const gcCond = "replaced_at IS NOT NULL AND replaced_at < ? AND NOT EXISTS (SELECT 1 FROM execution_records r WHERE r.version_id = blueprint_versions.id)"

func CountGCVersions(ctx context.Context, db *gorm.DB, groupID int64, cutoff time.Time) (int64, error) {
	var n int64
	err := db.WithContext(ctx).Model(&BlueprintVersion{}).Where("group_id = ? AND "+gcCond, groupID, cutoff).Count(&n).Error
	return n, translate(err)
}

func CountAllGCVersions(ctx context.Context, db *gorm.DB, cutoff time.Time) (groups, versions int64, err error) {
	var row struct {
		Groups   int64
		Versions int64
	}
	err = db.WithContext(ctx).Model(&BlueprintVersion{}).
		Select("COUNT(DISTINCT group_id) AS groups, COUNT(*) AS versions").
		Where(gcCond, cutoff).Scan(&row).Error
	return row.Groups, row.Versions, translate(err)
}

type GCGroup struct {
	ID    int64
	Title string
}

func ListGCGroups(ctx context.Context, db *gorm.DB, cutoff time.Time) ([]GCGroup, error) {
	var out []GCGroup
	err := db.WithContext(ctx).Model(&Group{}).Select("id, title").
		Where("id IN (?)", db.Model(&BlueprintVersion{}).Distinct("group_id").Where(gcCond, cutoff)).
		Order("id").Scan(&out).Error
	return out, translate(err)
}

func DeleteGCVersions(ctx context.Context, tx *gorm.DB, groupID int64, cutoff time.Time) (int64, error) {
	res := tx.WithContext(ctx).Exec("DELETE FROM blueprint_versions WHERE group_id = ? AND "+gcCond, groupID, cutoff)
	return res.RowsAffected, translate(res.Error)
}
