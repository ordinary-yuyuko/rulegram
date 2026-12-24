package store

import (
	"context"
	"time"

	"gorm.io/gorm"
)

func ListPurgeCandidates(ctx context.Context, db *gorm.DB, leftBefore time.Time) ([]Group, error) {
	var out []Group
	err := db.WithContext(ctx).
		Where("bot_status = ? AND left_at < ? AND (purged_at IS NULL OR purged_at < left_at)", BotStatusLeft, leftBefore.UTC()).
		Order("id").Find(&out).Error
	return out, translate(err)
}

func ListGroupBlueprintIDs(ctx context.Context, db *gorm.DB, groupID int64) ([]int64, error) {
	var ids []int64
	err := db.WithContext(ctx).Model(&Blueprint{}).Where("group_id = ?", groupID).Order("id").Pluck("id", &ids).Error
	return ids, translate(err)
}

func PurgeGroupContent(ctx context.Context, tx *gorm.DB, groupID int64, at time.Time) error {
	tx = tx.WithContext(ctx)
	if _, _, err := ClearServiceBot(ctx, tx, groupID, UnboundGroupPurged, at); err != nil {
		return translate(err)
	}
	// Steps 1–5 must run in this order: versions have no foreign key to blueprints, so they do not go
	// with them and are deleted by hand; records → versions and blueprints → folders do not cascade,
	// so deleting in another order is blocked by those foreign keys.
	for _, m := range []any{
		&ExecutionRecord{}, &ActionLog{}, &BlueprintVersion{}, &Blueprint{}, &BlueprintFolder{},
		&GroupLLMUpstream{}, &GroupAdmin{}, &ImageRef{}, &GroupKVItem{}, &GroupKVKey{}, &GroupKVStats{}, &UserBotGrant{},
	} {
		if err := tx.Where("group_id = ?", groupID).Delete(m).Error; err != nil {
			return translate(err)
		}
	}
	// 必须和删内容在同一个事务里：留在外面的话，导出行和群内容可能一个清了一个没清
	if err := RevokeGroupExports(ctx, tx, groupID, at); err != nil {
		return err
	}
	err := tx.Model(&Group{}).Where("id = ?", groupID).Updates(map[string]any{
		"delete_service_messages":  "[]",
		"mute_channel_as_ban":      false,
		"llm_upstream_delegation":  false,
		"record_export_delegation": false,
		"service_bot_delegation":   false,
		"send_nodes_delegation":    false,
		"retention_records":        nil,
		"retention_days":           nil,
		"admins_synced_at":         nil,
		"purged_at":                at.UTC(),
	}).Error
	return translate(err)
}
