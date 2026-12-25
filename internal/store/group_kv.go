package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func TouchGroupKV(ctx context.Context, tx *gorm.DB, groupID int64) (GroupKVStats, error) {
	var s GroupKVStats
	err := tx.WithContext(ctx).Raw(
		"INSERT INTO group_kv_stats (group_id, items, rev) VALUES (?, 0, 1) "+
			"ON CONFLICT (group_id) DO UPDATE SET rev = group_kv_stats.rev + 1 RETURNING group_id, items, rev", groupID).
		Scan(&s).Error
	return s, translate(err)
}

func AddGroupKVItems(ctx context.Context, tx *gorm.DB, groupID, delta int64) error {
	if delta == 0 {
		return nil
	}
	err := tx.WithContext(ctx).Model(&GroupKVStats{}).Where("group_id = ?", groupID).
		Update("items", gorm.Expr("items + ?", delta)).Error
	return translate(err)
}

func GetGroupKVKey(ctx context.Context, db *gorm.DB, groupID int64, name []byte) (*GroupKVKey, error) {
	var k GroupKVKey
	err := db.WithContext(ctx).Where("group_id = ? AND name = ?", groupID, name).Take(&k).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil //nolint:nilnil // a missing row is a normal answer here, callers branch on nil
	}
	if err != nil {
		return nil, err
	}
	return &k, nil
}

func GroupKVFieldHash(field []byte) []byte {
	h := sha256.Sum256(field)
	return h[:]
}

func GetGroupKVItem(ctx context.Context, db *gorm.DB, groupID int64, name, field []byte) (*GroupKVItem, error) {
	var it GroupKVItem
	err := db.WithContext(ctx).Where("group_id = ? AND name = ? AND field_hash = ?", groupID, name, GroupKVFieldHash(field)).Take(&it).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil //nolint:nilnil // a missing row is a normal answer here, callers branch on nil
	}
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(it.Field, field) {
		return nil, nil //nolint:nilnil // a missing row is a normal answer here, callers branch on nil
	}
	return &it, nil
}

func PutGroupKVKey(ctx context.Context, tx *gorm.DB, groupID int64, k *GroupKVKey) error {
	k.GroupID = groupID
	if k.ExpiresAt != nil {
		at := k.ExpiresAt.UTC().Truncate(time.Millisecond)
		k.ExpiresAt = &at
	}
	err := tx.WithContext(ctx).Omit(clause.Associations).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "group_id"}, {Name: "name"}},
		DoUpdates: clause.AssignmentColumns([]string{"type", "value", "items", "expires_at"}),
	}).Create(k).Error
	return translate(err)
}

func PutGroupKVItem(ctx context.Context, tx *gorm.DB, groupID int64, it *GroupKVItem) error {
	it.GroupID = groupID
	if it.Field == nil {
		it.Field = []byte{}
	}
	it.FieldHash = GroupKVFieldHash(it.Field)
	err := tx.WithContext(ctx).Omit(clause.Associations).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "group_id"}, {Name: "name"}, {Name: "field_hash"}},
		DoUpdates: clause.AssignmentColumns([]string{"field", "value"}),
	}).Create(it).Error
	return translate(err)
}

func DeleteGroupKVKey(ctx context.Context, tx *gorm.DB, groupID int64, name []byte) error {
	tx = tx.WithContext(ctx)
	if err := tx.Where("group_id = ? AND name = ?", groupID, name).Delete(&GroupKVItem{}).Error; err != nil {
		return translate(err)
	}
	return translate(tx.Where("group_id = ? AND name = ?", groupID, name).Delete(&GroupKVKey{}).Error)
}

func DeleteGroupKVItem(ctx context.Context, tx *gorm.DB, groupID int64, name, field []byte) error {
	err := tx.WithContext(ctx).Where("group_id = ? AND name = ? AND field_hash = ? AND field = ?", groupID, name, GroupKVFieldHash(field), nonNil(field)).
		Delete(&GroupKVItem{}).Error
	return translate(err)
}

func nonNil(b []byte) []byte {
	if b == nil {
		return []byte{}
	}
	return b
}

func SumExpiredGroupKV(ctx context.Context, db *gorm.DB, groupID int64, now time.Time) (int64, error) {
	var n int64
	err := db.WithContext(ctx).Model(&GroupKVKey{}).Select("COALESCE(SUM(items), 0)").
		Where("group_id = ? AND expires_at < ?", groupID, now.UTC()).Scan(&n).Error
	return n, err
}

func prefixEnd(prefix []byte) []byte {
	end := bytes.Clone(prefix)
	for len(end) > 0 && end[len(end)-1] == 0xFF {
		end = end[:len(end)-1]
	}
	if len(end) == 0 {
		return nil
	}
	end[len(end)-1]++
	return end
}

func ListGroupKVKeys(ctx context.Context, db *gorm.DB, groupID int64, prefix []byte, now time.Time, offset, limit int) ([]GroupKVKey, int64, error) {
	q := func() *gorm.DB {
		q := db.WithContext(ctx).Model(&GroupKVKey{}).Where("group_id = ? AND (expires_at IS NULL OR expires_at >= ?)", groupID, now.UTC())
		if len(prefix) > 0 {
			q = q.Where("name >= ?", prefix)
			if end := prefixEnd(prefix); end != nil {
				q = q.Where("name < ?", end)
			}
		}
		return q
	}
	var rows []GroupKVKey
	if err := q().Order("name").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	var total int64
	if err := q().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func ListGroupKVItems(ctx context.Context, db *gorm.DB, groupID int64, name []byte, offset, limit int) ([]GroupKVItem, error) {
	var rows []GroupKVItem
	err := db.WithContext(ctx).Where("group_id = ? AND name = ?", groupID, name).Order("field_hash").Offset(offset).Limit(limit).Find(&rows).Error
	return rows, err
}

func ListAllGroupKVItems(ctx context.Context, db *gorm.DB, groupID int64) ([]GroupKVItem, error) {
	var rows []GroupKVItem
	err := db.WithContext(ctx).Where("group_id = ?", groupID).Order("name").Order("field_hash").Find(&rows).Error
	return rows, err
}

func ListAllGroupKVKeys(ctx context.Context, db *gorm.DB, groupID int64) ([]GroupKVKey, error) {
	var rows []GroupKVKey
	err := db.WithContext(ctx).Where("group_id = ?", groupID).Order("name").Find(&rows).Error
	return rows, err
}

func DeleteGroupKVBatch(ctx context.Context, tx *gorm.DB, groupID int64, onlyExpired bool, now time.Time, limit int) (int64, bool, error) {
	tx = tx.WithContext(ctx)
	q := tx.Model(&GroupKVKey{}).Select("name", "items").Where("group_id = ?", groupID)
	if onlyExpired {
		q = q.Where("expires_at < ?", now.UTC())
	}
	var rows []GroupKVKey
	if err := q.Order("name").Limit(limit + 1).Find(&rows).Error; err != nil {
		return 0, false, err
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	if len(rows) == 0 {
		return 0, false, nil
	}
	names := make([]any, len(rows))
	var items int64
	for i, r := range rows {
		names[i] = r.Name
		items += r.Items
	}
	if err := tx.Where("group_id = ? AND name IN ?", groupID, names).Delete(&GroupKVItem{}).Error; err != nil {
		return 0, false, translate(err)
	}
	if err := tx.Where("group_id = ? AND name IN ?", groupID, names).Delete(&GroupKVKey{}).Error; err != nil {
		return 0, false, translate(err)
	}
	return items, more, nil
}

func DeleteAllGroupKV(ctx context.Context, tx *gorm.DB, groupID int64) error {
	tx = tx.WithContext(ctx)
	for _, m := range []any{&GroupKVItem{}, &GroupKVKey{}} {
		if err := tx.Where("group_id = ?", groupID).Delete(m).Error; err != nil {
			return translate(err)
		}
	}
	return nil
}

func SetGroupKVItems(ctx context.Context, tx *gorm.DB, groupID, items int64) error {
	return translate(tx.WithContext(ctx).Model(&GroupKVStats{}).Where("group_id = ?", groupID).Update("items", items).Error)
}

type GroupKVUsageRow struct {
	Items   int64
	Expired int64
}

func GroupKVUsage(ctx context.Context, db *gorm.DB, groupIDs []int64, now time.Time) (map[int64]GroupKVUsageRow, error) {
	out := make(map[int64]GroupKVUsageRow, len(groupIDs))
	if len(groupIDs) == 0 {
		return out, nil
	}
	var stats []GroupKVStats
	if err := db.WithContext(ctx).Where("group_id IN ?", groupIDs).Find(&stats).Error; err != nil {
		return nil, err
	}
	for _, s := range stats {
		out[s.GroupID] = GroupKVUsageRow{Items: s.Items}
	}
	var exp []struct {
		GroupID int64
		N       int64
	}
	err := db.WithContext(ctx).Model(&GroupKVKey{}).Select("group_id, SUM(items) AS n").
		Where("group_id IN ? AND expires_at < ?", groupIDs, now.UTC()).Group("group_id").Scan(&exp).Error
	if err != nil {
		return nil, err
	}
	for _, e := range exp {
		r := out[e.GroupID]
		r.Expired = e.N
		out[e.GroupID] = r
	}
	return out, nil
}

func SetGroupKVSettings(ctx context.Context, db *gorm.DB, groupID int64, itemLimit, rate, burst *int, disabled bool) error {
	res := db.WithContext(ctx).Model(&Group{}).Where("id = ?", groupID).Updates(map[string]any{
		"kv_item_limit": itemLimit, "kv_rate": rate, "kv_burst": burst, "kv_disabled": disabled,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
