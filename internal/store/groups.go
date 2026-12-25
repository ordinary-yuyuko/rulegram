package store

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func LockGroupByChatID(ctx context.Context, tx *gorm.DB, chatID int64) (*Group, error) {
	var g Group
	err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("chat_id = ?", chatID).Take(&g).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil //nolint:nilnil // a missing row is a normal answer here, callers branch on nil
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

func CreateGroup(ctx context.Context, tx *gorm.DB, g *Group) error {
	return tx.WithContext(ctx).Create(g).Error
}

func UpdateGroup(ctx context.Context, tx *gorm.DB, g *Group, fields ...string) error {
	if len(fields) == 0 {
		return nil
	}
	cols := make([]any, 0, len(fields)-1)
	for _, f := range fields[1:] {
		cols = append(cols, f)
	}
	return tx.WithContext(ctx).Model(g).Select(fields[0], cols...).Updates(g).Error
}

func DeleteGroup(ctx context.Context, tx *gorm.DB, id int64) error {
	return tx.WithContext(ctx).Delete(&Group{}, id).Error
}

func ReplaceGroupAdmins(ctx context.Context, tx *gorm.DB, groupID int64, admins []GroupAdmin) error {
	if err := tx.WithContext(ctx).Where("group_id = ?", groupID).Delete(&GroupAdmin{}).Error; err != nil {
		return err
	}
	if len(admins) == 0 {
		return nil
	}
	for i := range admins {
		admins[i].GroupID = groupID
	}
	return tx.WithContext(ctx).Omit(clause.Associations).Create(&admins).Error
}

func UpsertGroupAdmin(ctx context.Context, tx *gorm.DB, a GroupAdmin) error {
	return tx.WithContext(ctx).Omit(clause.Associations).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "group_id"}, {Name: "telegram_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"admin_type", "display_name"}),
	}).Create(&a).Error
}

func DeleteGroupAdmin(ctx context.Context, tx *gorm.DB, groupID, telegramID int64) error {
	return tx.WithContext(ctx).Where("group_id = ? AND telegram_id = ?", groupID, telegramID).Delete(&GroupAdmin{}).Error
}

func GetGroup(ctx context.Context, db *gorm.DB, id int64) (*Group, error) {
	var g Group
	err := db.WithContext(ctx).Take(&g, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

func GetGroupByChatID(ctx context.Context, db *gorm.DB, chatID int64) (*Group, error) {
	var g Group
	err := db.WithContext(ctx).Where("chat_id = ?", chatID).Take(&g).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

func ListGroupAdmins(ctx context.Context, db *gorm.DB, groupID int64) ([]GroupAdmin, error) {
	var out []GroupAdmin
	err := db.WithContext(ctx).Where("group_id = ?", groupID).Order("admin_type DESC, telegram_id").Find(&out).Error
	return out, err
}

type GroupAdminLanguage struct {
	TelegramID   int64
	AdminType    string
	DisplayName  string
	Username     *string
	LanguageCode *string
}

func ListGroupAdminsWithLanguage(ctx context.Context, db *gorm.DB, groupID int64) ([]GroupAdminLanguage, error) {
	var out []GroupAdminLanguage
	err := db.WithContext(ctx).Table("group_admins").
		Select("group_admins.telegram_id, group_admins.admin_type, group_admins.display_name, group_admins.username, users.language_code").
		Joins("LEFT JOIN users ON users.telegram_id = group_admins.telegram_id").
		Where("group_admins.group_id = ?", groupID).
		Order("group_admins.admin_type DESC, group_admins.telegram_id").
		Scan(&out).Error
	return out, err
}

func GetGroupAdmin(ctx context.Context, db *gorm.DB, groupID, telegramID int64) (*GroupAdmin, error) {
	var a GroupAdmin
	err := db.WithContext(ctx).Where("group_id = ? AND telegram_id = ?", groupID, telegramID).Take(&a).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func LockGroupByID(ctx context.Context, tx *gorm.DB, id int64) (*Group, error) {
	var g Group
	err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&g, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

func SetGroupSettings(ctx context.Context, db *gorm.DB, groupID int64, deleteServiceMessages string, muteChannelAsBan bool) error {
	res := db.WithContext(ctx).Model(&Group{}).Where("id = ?", groupID).UpdateColumns(map[string]any{
		"delete_service_messages": deleteServiceMessages,
		"mute_channel_as_ban":     muteChannelAsBan,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
