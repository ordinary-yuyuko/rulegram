package store

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
)

func SetServiceBot(ctx context.Context, tx *gorm.DB, groupID int64, kind string, botID int64, at time.Time) error {
	var id *int64
	switch kind {
	case ServiceBotKindInstance:
	case ServiceBotKindUser:
		if botID <= 0 {
			return fmt.Errorf("service bot: user kind needs a bot id")
		}
		id = &botID
	default:
		return fmt.Errorf("service bot: unknown kind %q", kind)
	}
	tx = tx.WithContext(ctx)
	// Must stay the transaction's first statement and a real write: SQLite has no row locks, so
	// this write is what serializes binding changes of one group on both databases.
	res := tx.Model(&Group{}).Where("id = ?", groupID).UpdateColumn("service_bot_epoch", gorm.Expr("service_bot_epoch + 1"))
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return tx.Model(&Group{}).Where("id = ?", groupID).UpdateColumns(map[string]any{
		"service_bot_kind":       kind,
		"service_bot_id":         id,
		"unbound_reason":         nil,
		"unbound_at":             nil,
		"service_bot_down_since": nil,
	}).Error
}

func ClearServiceBot(ctx context.Context, tx *gorm.DB, groupID int64, reason string, at time.Time) (was ServiceBotRef, changed bool, err error) {
	tx = tx.WithContext(ctx)
	// Same as SetServiceBot: the transaction's first statement, and a real write.
	res := tx.Model(&Group{}).Where("id = ? AND service_bot_kind IN ?", groupID, []string{ServiceBotKindInstance, ServiceBotKindUser}).
		UpdateColumn("service_bot_epoch", gorm.Expr("service_bot_epoch + 1"))
	if res.Error != nil {
		return ServiceBotRef{}, false, res.Error
	}
	if res.RowsAffected == 0 {
		return ServiceBotRef{}, false, nil
	}
	var g Group
	if err := tx.Select("service_bot_kind", "service_bot_id").Take(&g, groupID).Error; err != nil {
		return ServiceBotRef{}, false, err
	}
	was = ServiceBotRef{Kind: g.ServiceBotKind}
	if g.ServiceBotID != nil {
		was.BotID = *g.ServiceBotID
	}
	err = tx.Model(&Group{}).Where("id = ?", groupID).UpdateColumns(map[string]any{
		"service_bot_kind":       ServiceBotKindNone,
		"service_bot_id":         nil,
		"unbound_reason":         reason,
		"unbound_at":             at,
		"service_bot_down_since": nil,
	}).Error
	if err != nil {
		return ServiceBotRef{}, false, err
	}
	return was, true, nil
}

func SetInstanceBotGrant(ctx context.Context, db *gorm.DB, groupID int64, grant *bool) error {
	res := db.WithContext(ctx).Model(&Group{}).Where("id = ?", groupID).UpdateColumn("instance_bot_grant", grant)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func CountImplicitInstanceBotGroups(ctx context.Context, db *gorm.DB) (int64, error) {
	var n int64
	err := db.WithContext(ctx).Model(&Group{}).
		Where("bot_status = ? AND service_bot_kind = ?", BotStatusPresent, "").
		Where("instance_bot_grant IS NULL OR instance_bot_grant = ?", true).
		Count(&n).Error
	return n, err
}
