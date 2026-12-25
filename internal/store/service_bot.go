package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	UnboundGroupPurged = "group_purged"
	UnboundGroupMerged = "group_merged"
)

func SetServiceBot(ctx context.Context, tx *gorm.DB, groupID int64, kind string, botID int64, at time.Time) error {
	var id *int64
	switch kind {
	case ServiceBotKindInstance:
	case ServiceBotKindUser:
		if botID <= 0 {
			return errors.New("service bot: user kind needs a bot id")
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
	prev, err := currentServiceBot(tx, groupID)
	if err != nil {
		return err
	}
	err = tx.Model(&Group{}).Where("id = ?", groupID).UpdateColumns(map[string]any{
		"service_bot_kind":       kind,
		"service_bot_id":         id,
		"unbound_reason":         nil,
		"unbound_at":             nil,
		"service_bot_down_since": nil,
	}).Error
	if err != nil {
		return err
	}
	if kind == ServiceBotKindUser {
		if err := tx.Model(&UserBot{}).Where("bot_id = ?", botID).UpdateColumn("idle_since", nil).Error; err != nil {
			return err
		}
	}
	if prev.Kind == ServiceBotKindUser && (kind != ServiceBotKindUser || prev.BotID != botID) {
		return markIdleIfUnused(tx, prev.BotID, at)
	}
	return nil
}

func currentServiceBot(tx *gorm.DB, groupID int64) (ServiceBotRef, error) {
	var g Group
	if err := tx.Select("service_bot_kind", "service_bot_id").Take(&g, groupID).Error; err != nil {
		return ServiceBotRef{}, err
	}
	ref := ServiceBotRef{Kind: g.ServiceBotKind}
	if g.ServiceBotID != nil {
		ref.BotID = *g.ServiceBotID
	}
	return ref, nil
}

func markIdleIfUnused(tx *gorm.DB, botID int64, at time.Time) error {
	inUse := tx.Model(&Group{}).Select("1").Where("service_bot_kind = ? AND service_bot_id = ?", ServiceBotKindUser, botID)
	return tx.Model(&UserBot{}).Where("bot_id = ? AND idle_since IS NULL AND NOT EXISTS (?)", botID, inUse).
		UpdateColumn("idle_since", at).Error
}

func ClearServiceBot(ctx context.Context, tx *gorm.DB, groupID int64, reason string, at time.Time) (was ServiceBotRef, changed bool, err error) {
	return clearServiceBot(ctx, tx, groupID, reason, at, "service_bot_kind IN ?", []string{ServiceBotKindInstance, ServiceBotKindUser})
}

func ClearUserServiceBot(ctx context.Context, tx *gorm.DB, groupID, botID int64, reason string, at time.Time) (bool, error) {
	_, changed, err := clearServiceBot(ctx, tx, groupID, reason, at, "service_bot_kind = ? AND service_bot_id = ?", ServiceBotKindUser, botID)
	return changed, err
}

func ClearDeadUserServiceBot(ctx context.Context, tx *gorm.DB, groupID, botID int64, downBefore time.Time, reason string, at time.Time) (bool, error) {
	_, changed, err := clearServiceBot(ctx, tx, groupID, reason, at,
		"service_bot_kind = ? AND service_bot_id = ? AND service_bot_down_since < ?", ServiceBotKindUser, botID, downBefore)
	return changed, err
}

func UnbindUserBotEverywhere(ctx context.Context, tx *gorm.DB, botID int64, reason string, at time.Time) ([]Group, error) {
	tx = tx.WithContext(ctx)
	var out []Group
	err := tx.Model(&out).Clauses(clause.Returning{}).
		Where("service_bot_kind = ? AND service_bot_id = ?", ServiceBotKindUser, botID).
		Updates(map[string]any{
			"service_bot_epoch":      gorm.Expr("service_bot_epoch + 1"),
			"service_bot_kind":       ServiceBotKindNone,
			"service_bot_id":         nil,
			"unbound_reason":         reason,
			"unbound_at":             at,
			"service_bot_down_since": nil,
		}).Error
	if err != nil {
		return nil, err
	}
	if len(out) > 0 {
		if err := markIdleIfUnused(tx, botID, at); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func ListGroupsUsingUserBot(ctx context.Context, db *gorm.DB, botID int64) ([]Group, error) {
	var out []Group
	err := db.WithContext(ctx).Where("service_bot_kind = ? AND service_bot_id = ?", ServiceBotKindUser, botID).Order("id").Find(&out).Error
	return out, err
}

func clearServiceBot(ctx context.Context, tx *gorm.DB, groupID int64, reason string, at time.Time, cond string, args ...any) (was ServiceBotRef, changed bool, err error) {
	tx = tx.WithContext(ctx)
	// Same as SetServiceBot: the transaction's first statement, and a real write.
	res := tx.Model(&Group{}).Where("id = ?", groupID).Where(cond, args...).
		UpdateColumn("service_bot_epoch", gorm.Expr("service_bot_epoch + 1"))
	if res.Error != nil {
		return ServiceBotRef{}, false, res.Error
	}
	if res.RowsAffected == 0 {
		return ServiceBotRef{}, false, nil
	}
	was, err = currentServiceBot(tx, groupID)
	if err != nil {
		return ServiceBotRef{}, false, err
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
	if was.Kind == ServiceBotKindUser {
		if err := markIdleIfUnused(tx, was.BotID, at); err != nil {
			return ServiceBotRef{}, false, err
		}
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
