package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func CountStoredSecrets(ctx context.Context, db *gorm.DB) (platformKeys, groupLLMUpstreams, userBotTokens int64, err error) {
	db = db.WithContext(ctx)
	if err = db.Model(&LLMUpstream{}).Where("key_ciphertext IS NOT NULL").Count(&platformKeys).Error; err != nil {
		return 0, 0, 0, err
	}
	if err = db.Model(&GroupLLMUpstream{}).Count(&groupLLMUpstreams).Error; err != nil {
		return 0, 0, 0, err
	}
	if err = db.Model(&UserBot{}).Where("token_ciphertext IS NOT NULL").Count(&userBotTokens).Error; err != nil {
		return 0, 0, 0, err
	}
	return platformKeys, groupLLMUpstreams, userBotTokens, nil
}

func ResetSecrets(ctx context.Context, db *gorm.DB) (cleared, deleted, userBotTokens int64, err error) {
	now := time.Now().UTC()
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&LLMUpstream{}).Where("key_ciphertext IS NOT NULL").
			Updates(map[string]any{"key_ciphertext": nil, "key_last4": nil, "rev": gorm.Expr("rev + 1")})
		if res.Error != nil {
			return res.Error
		}
		cleared = res.RowsAffected
		res = tx.Where("1 = 1").Delete(&GroupLLMUpstream{})
		if res.Error != nil {
			return res.Error
		}
		deleted = res.RowsAffected
		if err := tx.Model(&UserBot{}).Where("token_ciphertext IS NOT NULL").Count(&userBotTokens).Error; err != nil {
			return err
		}
		err := tx.Model(&UserBot{}).Where("1 = 1").UpdateColumns(map[string]any{
			"token_ciphertext": nil,
			"token_state":      UserBotTokenInvalid,
			"token_invalid_at": gorm.Expr("COALESCE(token_invalid_at, ?)", now),
		}).Error
		if err != nil {
			return err
		}
		return DeleteSetting(ctx, tx, SettingSecretsCheck)
	})
	if err != nil {
		return 0, 0, 0, err
	}
	return cleared, deleted, userBotTokens, nil
}

type LLMUpstreamRow struct {
	LLMUpstream

	PresetCount int64
}

type TemplateRow struct {
	LLMUpstreamTemplate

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

func CreateLLMUpstream(ctx context.Context, tx *gorm.DB, c *LLMUpstream) error {
	return translate(tx.WithContext(ctx).Create(c).Error)
}

func GetLLMUpstream(ctx context.Context, db *gorm.DB, id int64) (*LLMUpstream, error) {
	return takeOne[LLMUpstream](ctx, db, false, "id = ?", id)
}

func LockLLMUpstream(ctx context.Context, tx *gorm.DB, id int64) (*LLMUpstream, error) {
	return takeOne[LLMUpstream](ctx, tx, true, "id = ?", id)
}

func ListLLMUpstreams(ctx context.Context, db *gorm.DB) ([]LLMUpstreamRow, error) {
	db = db.WithContext(ctx)
	var chs []LLMUpstream
	if err := db.Order("id").Find(&chs).Error; err != nil {
		return nil, translate(err)
	}
	var counts []idCount
	if err := db.Model(&LLMUpstreamPreset{}).Select("llm_upstream_id AS id, COUNT(*) AS n").Group("llm_upstream_id").Scan(&counts).Error; err != nil {
		return nil, translate(err)
	}
	byID := make(map[int64]int64, len(counts))
	for _, c := range counts {
		byID[c.ID] = c.N
	}
	out := make([]LLMUpstreamRow, len(chs))
	for i, c := range chs {
		out[i] = LLMUpstreamRow{LLMUpstream: c, PresetCount: byID[c.ID]}
	}
	return out, nil
}

func DeleteLLMUpstream(ctx context.Context, tx *gorm.DB, id int64) error {
	return deleteWhere(ctx, tx, &LLMUpstream{}, "id = ?", id)
}

func UpdateLLMUpstream(ctx context.Context, tx *gorm.DB, c *LLMUpstream, fields ...string) error {
	return updateFields(ctx, tx, c, fields)
}

func BumpLLMUpstreamRev(ctx context.Context, tx *gorm.DB, id int64) error {
	return translate(tx.WithContext(ctx).Model(&LLMUpstream{}).Where("id = ?", id).
		UpdateColumn("rev", gorm.Expr("rev + 1")).Error)
}

func CreateLLMUpstreamPreset(ctx context.Context, tx *gorm.DB, m *LLMUpstreamPreset) error {
	return translate(tx.WithContext(ctx).Omit(clause.Associations).Create(m).Error)
}

func GetLLMUpstreamPreset(ctx context.Context, db *gorm.DB, llmUpstreamID, presetID int64) (*LLMUpstreamPreset, error) {
	return takeOne[LLMUpstreamPreset](ctx, db, false, "id = ? AND llm_upstream_id = ?", presetID, llmUpstreamID)
}

func ListLLMUpstreamPresets(ctx context.Context, db *gorm.DB, llmUpstreamID int64) ([]LLMUpstreamPreset, error) {
	var out []LLMUpstreamPreset
	err := db.WithContext(ctx).Where("llm_upstream_id = ?", llmUpstreamID).Order("id").Find(&out).Error
	return out, translate(err)
}

func UpdateLLMUpstreamPreset(ctx context.Context, tx *gorm.DB, m *LLMUpstreamPreset, fields ...string) error {
	return updateFields(ctx, tx, m, fields)
}

func DeleteLLMUpstreamPreset(ctx context.Context, tx *gorm.DB, llmUpstreamID, presetID int64) error {
	return deleteWhere(ctx, tx, &LLMUpstreamPreset{}, "id = ? AND llm_upstream_id = ?", presetID, llmUpstreamID)
}

func CreateTemplate(ctx context.Context, tx *gorm.DB, t *LLMUpstreamTemplate) error {
	return translate(tx.WithContext(ctx).Create(t).Error)
}

func GetTemplate(ctx context.Context, db *gorm.DB, id int64) (*LLMUpstreamTemplate, error) {
	return takeOne[LLMUpstreamTemplate](ctx, db, false, "id = ?", id)
}

func LockTemplate(ctx context.Context, tx *gorm.DB, id int64) (*LLMUpstreamTemplate, error) {
	return takeOne[LLMUpstreamTemplate](ctx, tx, true, "id = ?", id)
}

func ListTemplates(ctx context.Context, db *gorm.DB) ([]TemplateRow, error) {
	db = db.WithContext(ctx)
	var tpls []LLMUpstreamTemplate
	if err := db.Order("id").Find(&tpls).Error; err != nil {
		return nil, translate(err)
	}
	var counts []idCount
	if err := db.Model(&GroupLLMUpstream{}).Select("template_id AS id, COUNT(DISTINCT group_id) AS n").Group("template_id").Scan(&counts).Error; err != nil {
		return nil, translate(err)
	}
	byID := make(map[int64]int64, len(counts))
	for _, c := range counts {
		byID[c.ID] = c.N
	}
	out := make([]TemplateRow, len(tpls))
	for i, t := range tpls {
		out[i] = TemplateRow{LLMUpstreamTemplate: t, GroupCount: byID[t.ID]}
	}
	return out, nil
}

func UpdateTemplate(ctx context.Context, tx *gorm.DB, t *LLMUpstreamTemplate, fields ...string) error {
	return updateFields(ctx, tx, t, fields)
}

func DeleteTemplate(ctx context.Context, tx *gorm.DB, id int64) error {
	return deleteWhere(ctx, tx, &LLMUpstreamTemplate{}, "id = ?", id)
}

func CountGroupLLMUpstreamsOfTemplate(ctx context.Context, tx *gorm.DB, templateID int64) (llmUpstreams, groups int64, err error) {
	var r struct {
		C int64
		G int64
	}
	err = tx.WithContext(ctx).Model(&GroupLLMUpstream{}).Select("COUNT(*) AS c, COUNT(DISTINCT group_id) AS g").
		Where("template_id = ?", templateID).Scan(&r).Error
	if err != nil {
		return 0, 0, translate(err)
	}
	return r.C, r.G, nil
}

func GetGroupLLMUpstreamLimit(ctx context.Context, db *gorm.DB) (limit int, by *int64, at *time.Time, err error) {
	s, err := GetSetting(ctx, db, SettingGroupLLMUpstreamLimit)
	if err != nil {
		return 0, nil, nil, translate(err)
	}
	if s == nil {
		return DefaultGroupLLMUpstreamLimit, nil, nil, nil
	}
	limit, err = strconv.Atoi(s.Value)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("setting %s: %w", SettingGroupLLMUpstreamLimit, err)
	}
	t := s.UpdatedAt
	return limit, s.UpdatedBy, &t, nil
}

func SetGroupLLMUpstreamLimit(ctx context.Context, tx *gorm.DB, n int, by int64, at time.Time) error {
	return translate(PutSetting(ctx, tx, SettingGroupLLMUpstreamLimit, strconv.Itoa(n), by, at))
}

type GroupBYOK struct {
	CustomBaseURL bool
	// The full proxy URL including any password; empty means no proxy.
	Proxy     string
	UpdatedBy *int64
	UpdatedAt *time.Time
}

func GetGroupBYOK(ctx context.Context, db *gorm.DB) (GroupBYOK, error) {
	var out GroupBYOK
	for _, key := range []string{SettingGroupCustomBaseURL, SettingGroupProxy} {
		s, err := GetSetting(ctx, db, key)
		if err != nil {
			return GroupBYOK{}, translate(err)
		}
		if s == nil {
			continue
		}
		if key == SettingGroupCustomBaseURL {
			out.CustomBaseURL = s.Value == "true"
		} else {
			out.Proxy = s.Value
		}
		if out.UpdatedAt == nil || s.UpdatedAt.After(*out.UpdatedAt) {
			t := s.UpdatedAt
			out.UpdatedAt, out.UpdatedBy = &t, s.UpdatedBy
		}
	}
	return out, nil
}

func SetGroupCustomBaseURL(ctx context.Context, tx *gorm.DB, on bool, by int64, at time.Time) error {
	return translate(PutSetting(ctx, tx, SettingGroupCustomBaseURL, strconv.FormatBool(on), by, at))
}

func SetGroupProxy(ctx context.Context, tx *gorm.DB, proxy string, by int64, at time.Time) error {
	return translate(PutSetting(ctx, tx, SettingGroupProxy, proxy, by, at))
}

type ProgramIdentity struct {
	Enabled bool   `json:"enabled"`
	Referer string `json:"referer"`
	Title   string `json:"title"`
}

func GetProgramIdentity(ctx context.Context, db *gorm.DB) (id *ProgramIdentity, by *int64, at *time.Time, err error) {
	s, err := GetSetting(ctx, db, SettingProgramIdentity)
	if err != nil {
		return nil, nil, nil, translate(err)
	}
	if s == nil {
		return nil, nil, nil, nil
	}
	var v ProgramIdentity
	if err := json.Unmarshal([]byte(s.Value), &v); err != nil {
		return nil, nil, nil, fmt.Errorf("setting %s: %w", SettingProgramIdentity, err)
	}
	t := s.UpdatedAt
	return &v, s.UpdatedBy, &t, nil
}

func SetProgramIdentity(ctx context.Context, tx *gorm.DB, v ProgramIdentity, by int64, at time.Time) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return translate(PutSetting(ctx, tx, SettingProgramIdentity, string(b), by, at))
}

func CreateGroupLLMUpstream(ctx context.Context, tx *gorm.DB, c *GroupLLMUpstream) error {
	c.KeyCiphertext = []byte{0x00}
	return translate(tx.WithContext(ctx).Omit(clause.Associations).Create(c).Error)
}

func SetGroupLLMUpstreamKey(ctx context.Context, tx *gorm.DB, id int64, ct []byte, last4 *string) error {
	return translate(tx.WithContext(ctx).Model(&GroupLLMUpstream{}).Where("id = ?", id).
		Select("key_ciphertext", "key_last4").
		Updates(map[string]any{"key_ciphertext": ct, "key_last4": last4}).Error)
}

func GetGroupLLMUpstream(ctx context.Context, db *gorm.DB, groupID, id int64) (*GroupLLMUpstream, error) {
	return takeOne[GroupLLMUpstream](ctx, db.Preload("Template"), false, "id = ? AND group_id = ?", id, groupID)
}

func ListGroupLLMUpstreams(ctx context.Context, db *gorm.DB, groupID int64) ([]GroupLLMUpstream, error) {
	var out []GroupLLMUpstream
	err := db.WithContext(ctx).Preload("Template").Where("group_id = ?", groupID).Order("id").Find(&out).Error
	return out, translate(err)
}

func CountGroupLLMUpstreams(ctx context.Context, tx *gorm.DB, groupID int64) (int64, error) {
	var n int64
	err := tx.WithContext(ctx).Model(&GroupLLMUpstream{}).Where("group_id = ?", groupID).Count(&n).Error
	return n, translate(err)
}

func UpdateGroupLLMUpstream(ctx context.Context, tx *gorm.DB, c *GroupLLMUpstream, fields ...string) error {
	return updateFields(ctx, tx, c, fields)
}

func DeleteGroupLLMUpstream(ctx context.Context, tx *gorm.DB, groupID, id int64) error {
	return deleteWhere(ctx, tx, &GroupLLMUpstream{}, "id = ? AND group_id = ?", id, groupID)
}

func InsertUsageRecord(ctx context.Context, db *gorm.DB, r *UsageRecord) error {
	return translate(db.WithContext(ctx).Create(r).Error)
}

type GroupQuotaRow struct {
	LLMUpstreamGroupQuota

	GroupTitle string
}

func GetGroupQuota(ctx context.Context, db *gorm.DB, llmUpstreamID, groupID int64) (*LLMUpstreamGroupQuota, error) {
	return takeOne[LLMUpstreamGroupQuota](ctx, db, false, "llm_upstream_id = ? AND group_id = ?", llmUpstreamID, groupID)
}

func ListGroupQuotasOfGroup(ctx context.Context, db *gorm.DB, groupID int64) ([]LLMUpstreamGroupQuota, error) {
	var out []LLMUpstreamGroupQuota
	err := db.WithContext(ctx).Where("group_id = ?", groupID).Order("llm_upstream_id").Find(&out).Error
	return out, translate(err)
}

func ListGroupQuotasOfLLMUpstream(ctx context.Context, db *gorm.DB, llmUpstreamID int64) ([]GroupQuotaRow, error) {
	var out []GroupQuotaRow
	err := db.WithContext(ctx).Table("llm_upstream_group_quotas AS q").
		Select("q.*, groups.title AS group_title").
		Joins("JOIN groups ON groups.id = q.group_id").
		Where("q.llm_upstream_id = ?", llmUpstreamID).
		Order("groups.title, groups.id").Scan(&out).Error
	return out, translate(err)
}

func UpsertGroupQuota(ctx context.Context, tx *gorm.DB, q *LLMUpstreamGroupQuota) error {
	return translate(tx.WithContext(ctx).Omit(clause.Associations).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "llm_upstream_id"}, {Name: "group_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"quota_unit", "quota_period", "quota_limit", "quota_input_tokens", "quota_output_tokens", "quota_cache_tokens", "updated_by", "updated_at"}),
	}).Create(q).Error)
}

func DeleteGroupQuota(ctx context.Context, tx *gorm.DB, llmUpstreamID, groupID int64) error {
	return deleteWhere(ctx, tx, &LLMUpstreamGroupQuota{}, "llm_upstream_id = ? AND group_id = ?", llmUpstreamID, groupID)
}
