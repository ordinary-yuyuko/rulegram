package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func NextTokenRev(ctx context.Context, tx *gorm.DB) (int64, error) {
	tx = tx.WithContext(ctx)
	res := tx.Model(&UserBotSeq{}).Where("id = ?", 1).UpdateColumn("token_rev", gorm.Expr("token_rev + 1"))
	if res.Error != nil {
		return 0, res.Error
	}
	if res.RowsAffected == 0 {
		return 0, ErrNotFound
	}
	var seq UserBotSeq
	if err := tx.Take(&seq, 1).Error; err != nil {
		return 0, err
	}
	return seq.TokenRev, nil
}

func CreateUserBot(ctx context.Context, tx *gorm.DB, b *UserBot) error {
	return translate(tx.WithContext(ctx).Create(b).Error)
}

func GetUserBot(ctx context.Context, db *gorm.DB, botID int64) (*UserBot, error) {
	var b UserBot
	if err := db.WithContext(ctx).Take(&b, "bot_id = ?", botID).Error; err != nil {
		return nil, notFound(err)
	}
	return &b, nil
}

func ListUserBots(ctx context.Context, db *gorm.DB) ([]UserBot, error) {
	var out []UserBot
	err := db.WithContext(ctx).Order("bot_id").Find(&out).Error
	return out, err
}

func ListUserBotsByOwner(ctx context.Context, db *gorm.DB, ownerTgID int64) ([]UserBot, error) {
	var out []UserBot
	err := db.WithContext(ctx).Where("owner_tg_id = ?", ownerTgID).Order("bot_id").Find(&out).Error
	return out, err
}

func CountUserBots(ctx context.Context, db *gorm.DB) (int64, error) {
	var n int64
	err := db.WithContext(ctx).Model(&UserBot{}).Count(&n).Error
	return n, err
}

func CountUserBotsByOwner(ctx context.Context, db *gorm.DB, ownerTgID int64) (int64, error) {
	var n int64
	err := db.WithContext(ctx).Model(&UserBot{}).Where("owner_tg_id = ?", ownerTgID).Count(&n).Error
	return n, err
}

func DeleteUserBot(ctx context.Context, tx *gorm.DB, botID int64) error {
	res := tx.WithContext(ctx).Where("bot_id = ?", botID).Delete(&UserBot{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func UpsertUserBotChat(ctx context.Context, tx *gorm.DB, c UserBotChat) error {
	return translate(tx.WithContext(ctx).Omit(clause.Associations).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "bot_id"}, {Name: "chat_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"status", "is_admin", "title", "type", "seen_at", "left_at"}),
	}).Create(&c).Error)
}

func TouchUserBotChat(ctx context.Context, tx *gorm.DB, c UserBotChat) error {
	c.Status, c.LeftAt = BotStatusPresent, nil
	return translate(tx.WithContext(ctx).Omit(clause.Associations).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "bot_id"}, {Name: "chat_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"status", "title", "type", "seen_at", "left_at"}),
	}).Create(&c).Error)
}

func GetUserBotChat(ctx context.Context, db *gorm.DB, botID, chatID int64) (*UserBotChat, error) {
	var c UserBotChat
	if err := db.WithContext(ctx).Take(&c, "bot_id = ? AND chat_id = ?", botID, chatID).Error; err != nil {
		return nil, notFound(err)
	}
	return &c, nil
}

func ListUserBotChats(ctx context.Context, db *gorm.DB, botID int64) ([]UserBotChat, error) {
	var out []UserBotChat
	err := db.WithContext(ctx).Where("bot_id = ?", botID).Order("chat_id").Find(&out).Error
	return out, err
}

func CreateUserBotGrantIfAbsent(ctx context.Context, tx *gorm.DB, g UserBotGrant) (bool, error) {
	res := tx.WithContext(ctx).Omit(clause.Associations).Clauses(clause.OnConflict{DoNothing: true}).Create(&g)
	if res.Error != nil {
		return false, translate(res.Error)
	}
	return res.RowsAffected > 0, nil
}

func SaveUserBotGrant(ctx context.Context, tx *gorm.DB, g UserBotGrant) error {
	return translate(tx.WithContext(ctx).Omit(clause.Associations).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "bot_id"}, {Name: "group_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"allowed", "owner_was_admin", "auto_off_reason", "auto_off_at", "changed_by", "changed_at",
		}),
	}).Create(&g).Error)
}

func GetUserBotGrant(ctx context.Context, db *gorm.DB, botID, groupID int64) (*UserBotGrant, error) {
	var g UserBotGrant
	if err := db.WithContext(ctx).Take(&g, "bot_id = ? AND group_id = ?", botID, groupID).Error; err != nil {
		return nil, notFound(err)
	}
	return &g, nil
}

func ListUserBotGrantsByGroup(ctx context.Context, db *gorm.DB, groupID int64) ([]UserBotGrant, error) {
	var out []UserBotGrant
	err := db.WithContext(ctx).Where("group_id = ?", groupID).Order("bot_id").Find(&out).Error
	return out, err
}

func ListUserBotGrantsByBot(ctx context.Context, db *gorm.DB, botID int64) ([]UserBotGrant, error) {
	var out []UserBotGrant
	err := db.WithContext(ctx).Where("bot_id = ?", botID).Order("group_id").Find(&out).Error
	return out, err
}

func BlockUserBot(ctx context.Context, tx *gorm.DB, botID, by int64, at time.Time) (bool, error) {
	res := tx.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&UserBotBlock{BotID: botID, BlockedBy: by, BlockedAt: at})
	return res.RowsAffected > 0, res.Error
}

func UnblockUserBot(ctx context.Context, tx *gorm.DB, botID int64) (bool, error) {
	res := tx.WithContext(ctx).Where("bot_id = ?", botID).Delete(&UserBotBlock{})
	return res.RowsAffected > 0, res.Error
}

func IsUserBotBlocked(ctx context.Context, db *gorm.DB, botID int64) (bool, error) {
	var n int64
	err := db.WithContext(ctx).Model(&UserBotBlock{}).Where("bot_id = ?", botID).Count(&n).Error
	return n > 0, err
}

func ListUserBotBlocks(ctx context.Context, db *gorm.DB) ([]UserBotBlock, error) {
	var out []UserBotBlock
	err := db.WithContext(ctx).Order("bot_id").Find(&out).Error
	return out, err
}

func GetBotRegistrant(ctx context.Context, db *gorm.DB, tgID int64) (*BotRegistrant, error) {
	var r BotRegistrant
	if err := db.WithContext(ctx).Take(&r, "tg_id = ?", tgID).Error; err != nil {
		return nil, notFound(err)
	}
	return &r, nil
}

func IsRegistrantBanned(ctx context.Context, db *gorm.DB, tgID int64) (bool, error) {
	var n int64
	err := db.WithContext(ctx).Model(&BotRegistrant{}).Where("tg_id = ? AND banned = ?", tgID, true).Count(&n).Error
	return n > 0, err
}

func SetRegistrantBanned(ctx context.Context, tx *gorm.DB, tgID int64, banned bool, by int64, at time.Time) (bool, error) {
	tx = tx.WithContext(ctx)
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&BotRegistrant{TgID: tgID}).Error; err != nil {
		return false, err
	}
	cols := map[string]any{"banned": banned, "banned_by": nil, "banned_at": nil}
	if banned {
		cols["banned_by"], cols["banned_at"] = by, at
	}
	res := tx.Model(&BotRegistrant{}).Where("tg_id = ? AND banned = ?", tgID, !banned).UpdateColumns(cols)
	return res.RowsAffected > 0, res.Error
}

func BumpRegistrantCount(ctx context.Context, tx *gorm.DB, tgID int64, day string) (int, error) {
	tx = tx.WithContext(ctx)
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&BotRegistrant{TgID: tgID}).Error; err != nil {
		return 0, err
	}
	err := tx.Model(&BotRegistrant{}).Where("tg_id = ?", tgID).UpdateColumns(map[string]any{
		"reg_count": gorm.Expr("CASE WHEN reg_day = ? THEN reg_count + 1 ELSE 1 END", day),
		"reg_day":   day,
	}).Error
	if err != nil {
		return 0, err
	}
	var r BotRegistrant
	if err := tx.Take(&r, "tg_id = ?", tgID).Error; err != nil {
		return 0, err
	}
	return r.RegCount, nil
}

func notFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}
