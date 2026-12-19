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

func CountStoredSecrets(ctx context.Context, db *gorm.DB) (platformKeys, groupChannels int64, err error) {
	db = db.WithContext(ctx)
	if err = db.Model(&Channel{}).Where("key_ciphertext IS NOT NULL").Count(&platformKeys).Error; err != nil {
		return 0, 0, err
	}
	if err = db.Model(&GroupChannel{}).Count(&groupChannels).Error; err != nil {
		return 0, 0, err
	}
	return platformKeys, groupChannels, nil
}

func ResetSecrets(ctx context.Context, db *gorm.DB) (cleared, deleted int64, err error) {
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&Channel{}).Where("key_ciphertext IS NOT NULL").
			Updates(map[string]any{"key_ciphertext": nil, "key_last4": nil, "rev": gorm.Expr("rev + 1")})
		if res.Error != nil {
			return res.Error
		}
		cleared = res.RowsAffected
		res = tx.Where("1 = 1").Delete(&GroupChannel{})
		if res.Error != nil {
			return res.Error
		}
		deleted = res.RowsAffected
		return DeleteSetting(ctx, tx, SettingSecretsCheck)
	})
	if err != nil {
		return 0, 0, err
	}
	return cleared, deleted, nil
}

type ChannelRow struct {
	Channel
	ModelCount int64
}

type TemplateRow struct {
	ChannelTemplate
	GroupCount int64
}

func takeOne[T any](ctx context.Context, db *gorm.DB, lock bool, query string, args ...any) (*T, error) {
	var v T
	q := db.WithContext(ctx)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := q.Where(query, args...).Take(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, translate(err)
	}
	return &v, nil
}

func updateFields(ctx context.Context, tx *gorm.DB, model any, fields []string) error {
	if len(fields) == 0 {
		return nil
	}
	cols := make([]any, 0, len(fields)-1)
	for _, f := range fields[1:] {
		cols = append(cols, f)
	}
	return translate(tx.WithContext(ctx).Model(model).Omit(clause.Associations).Select(fields[0], cols...).Updates(model).Error)
}

func deleteWhere(ctx context.Context, tx *gorm.DB, model any, query string, args ...any) error {
	res := tx.WithContext(ctx).Where(query, args...).Delete(model)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

type idCount struct {
	ID int64
	N  int64
}

func CreateChannel(ctx context.Context, tx *gorm.DB, c *Channel) error {
	return translate(tx.WithContext(ctx).Create(c).Error)
}

func GetChannel(ctx context.Context, db *gorm.DB, id int64) (*Channel, error) {
	return takeOne[Channel](ctx, db, false, "id = ?", id)
}

func LockChannel(ctx context.Context, tx *gorm.DB, id int64) (*Channel, error) {
	return takeOne[Channel](ctx, tx, true, "id = ?", id)
}

func ListChannels(ctx context.Context, db *gorm.DB) ([]ChannelRow, error) {
	db = db.WithContext(ctx)
	var chs []Channel
	if err := db.Order("id").Find(&chs).Error; err != nil {
		return nil, translate(err)
	}
	var counts []idCount
	if err := db.Model(&ChannelModel{}).Select("channel_id AS id, COUNT(*) AS n").Group("channel_id").Scan(&counts).Error; err != nil {
		return nil, translate(err)
	}
	byID := make(map[int64]int64, len(counts))
	for _, c := range counts {
		byID[c.ID] = c.N
	}
	out := make([]ChannelRow, len(chs))
	for i, c := range chs {
		out[i] = ChannelRow{Channel: c, ModelCount: byID[c.ID]}
	}
	return out, nil
}

func UpdateChannel(ctx context.Context, tx *gorm.DB, c *Channel, fields ...string) error {
	return updateFields(ctx, tx, c, fields)
}

func BumpChannelRev(ctx context.Context, tx *gorm.DB, id int64) error {
	return translate(tx.WithContext(ctx).Model(&Channel{}).Where("id = ?", id).
		UpdateColumn("rev", gorm.Expr("rev + 1")).Error)
}

func CreateChannelModel(ctx context.Context, tx *gorm.DB, m *ChannelModel) error {
	return translate(tx.WithContext(ctx).Omit(clause.Associations).Create(m).Error)
}

func GetChannelModel(ctx context.Context, db *gorm.DB, channelID, presetID int64) (*ChannelModel, error) {
	return takeOne[ChannelModel](ctx, db, false, "id = ? AND channel_id = ?", presetID, channelID)
}

func ListChannelModels(ctx context.Context, db *gorm.DB, channelID int64) ([]ChannelModel, error) {
	var out []ChannelModel
	err := db.WithContext(ctx).Where("channel_id = ?", channelID).Order("id").Find(&out).Error
	return out, translate(err)
}

func UpdateChannelModel(ctx context.Context, tx *gorm.DB, m *ChannelModel, fields ...string) error {
	return updateFields(ctx, tx, m, fields)
}

func DeleteChannelModel(ctx context.Context, tx *gorm.DB, channelID, presetID int64) error {
	return deleteWhere(ctx, tx, &ChannelModel{}, "id = ? AND channel_id = ?", presetID, channelID)
}

func CreateTemplate(ctx context.Context, tx *gorm.DB, t *ChannelTemplate) error {
	return translate(tx.WithContext(ctx).Create(t).Error)
}

func GetTemplate(ctx context.Context, db *gorm.DB, id int64) (*ChannelTemplate, error) {
	return takeOne[ChannelTemplate](ctx, db, false, "id = ?", id)
}

func LockTemplate(ctx context.Context, tx *gorm.DB, id int64) (*ChannelTemplate, error) {
	return takeOne[ChannelTemplate](ctx, tx, true, "id = ?", id)
}

func ListTemplates(ctx context.Context, db *gorm.DB) ([]TemplateRow, error) {
	db = db.WithContext(ctx)
	var tpls []ChannelTemplate
	if err := db.Order("id").Find(&tpls).Error; err != nil {
		return nil, translate(err)
	}
	var counts []idCount
	if err := db.Model(&GroupChannel{}).Select("template_id AS id, COUNT(DISTINCT group_id) AS n").Group("template_id").Scan(&counts).Error; err != nil {
		return nil, translate(err)
	}
	byID := make(map[int64]int64, len(counts))
	for _, c := range counts {
		byID[c.ID] = c.N
	}
	out := make([]TemplateRow, len(tpls))
	for i, t := range tpls {
		out[i] = TemplateRow{ChannelTemplate: t, GroupCount: byID[t.ID]}
	}
	return out, nil
}

func UpdateTemplate(ctx context.Context, tx *gorm.DB, t *ChannelTemplate, fields ...string) error {
	return updateFields(ctx, tx, t, fields)
}

func DeleteTemplate(ctx context.Context, tx *gorm.DB, id int64) error {
	return deleteWhere(ctx, tx, &ChannelTemplate{}, "id = ?", id)
}

func CountGroupChannelsOfTemplate(ctx context.Context, tx *gorm.DB, templateID int64) (channels, groups int64, err error) {
	var r struct {
		C int64
		G int64
	}
	err = tx.WithContext(ctx).Model(&GroupChannel{}).Select("COUNT(*) AS c, COUNT(DISTINCT group_id) AS g").
		Where("template_id = ?", templateID).Scan(&r).Error
	if err != nil {
		return 0, 0, translate(err)
	}
	return r.C, r.G, nil
}

func GetGroupChannelLimit(ctx context.Context, db *gorm.DB) (limit int, by *int64, at *time.Time, err error) {
	s, err := GetSetting(ctx, db, SettingGroupChannelLimit)
	if err != nil {
		return 0, nil, nil, translate(err)
	}
	if s == nil {
		return DefaultGroupChannelLimit, nil, nil, nil
	}
	limit, err = strconv.Atoi(s.Value)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("setting %s: %w", SettingGroupChannelLimit, err)
	}
	t := s.UpdatedAt
	return limit, s.UpdatedBy, &t, nil
}

func SetGroupChannelLimit(ctx context.Context, tx *gorm.DB, n int, by int64, at time.Time) error {
	return translate(PutSetting(ctx, tx, SettingGroupChannelLimit, strconv.Itoa(n), by, at))
}

func CreateGroupChannel(ctx context.Context, tx *gorm.DB, c *GroupChannel) error {
	c.KeyCiphertext = []byte{0x00}
	return translate(tx.WithContext(ctx).Omit(clause.Associations).Create(c).Error)
}

func SetGroupChannelKey(ctx context.Context, tx *gorm.DB, id int64, ct []byte, last4 *string) error {
	return translate(tx.WithContext(ctx).Model(&GroupChannel{}).Where("id = ?", id).
		Select("key_ciphertext", "key_last4").
		Updates(map[string]any{"key_ciphertext": ct, "key_last4": last4}).Error)
}

func GetGroupChannel(ctx context.Context, db *gorm.DB, groupID, id int64) (*GroupChannel, error) {
	return takeOne[GroupChannel](ctx, db.Preload("Template"), false, "id = ? AND group_id = ?", id, groupID)
}

func ListGroupChannels(ctx context.Context, db *gorm.DB, groupID int64) ([]GroupChannel, error) {
	var out []GroupChannel
	err := db.WithContext(ctx).Preload("Template").Where("group_id = ?", groupID).Order("id").Find(&out).Error
	return out, translate(err)
}

func CountGroupChannels(ctx context.Context, tx *gorm.DB, groupID int64) (int64, error) {
	var n int64
	err := tx.WithContext(ctx).Model(&GroupChannel{}).Where("group_id = ?", groupID).Count(&n).Error
	return n, translate(err)
}

func UpdateGroupChannel(ctx context.Context, tx *gorm.DB, c *GroupChannel, fields ...string) error {
	return updateFields(ctx, tx, c, fields)
}

func DeleteGroupChannel(ctx context.Context, tx *gorm.DB, groupID, id int64) error {
	return deleteWhere(ctx, tx, &GroupChannel{}, "id = ? AND group_id = ?", id, groupID)
}

func InsertUsageRecord(ctx context.Context, db *gorm.DB, r *UsageRecord) error {
	return translate(db.WithContext(ctx).Create(r).Error)
}
