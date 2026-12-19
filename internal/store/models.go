package store

import "time"

type User struct {
	ID           int64     `gorm:"primaryKey;autoIncrement"`
	TelegramID   int64     `gorm:"not null;uniqueIndex"`
	Username     *string   `gorm:"size:64"`
	DisplayName  string    `gorm:"size:256;not null"`
	LanguageCode *string   `gorm:"size:16"`
	FirstLoginAt time.Time `gorm:"not null"`
	LastLoginAt  time.Time `gorm:"not null"`
	CreatedAt    time.Time `gorm:"not null"`
	UpdatedAt    time.Time `gorm:"not null"`
}

type Session struct {
	ID         string    `gorm:"primaryKey;size:22"`
	TokenHash  []byte    `gorm:"size:32;not null;uniqueIndex"`
	UserID     int64     `gorm:"not null;index"`
	User       User      `gorm:"constraint:OnDelete:CASCADE"`
	CreatedAt  time.Time `gorm:"not null"`
	LastUsedAt time.Time `gorm:"not null"`
	ExpiresAt  time.Time `gorm:"not null;index"`
	IP         string    `gorm:"size:45;not null"`
	UserAgent  string    `gorm:"size:512;not null"`
	Browser    string    `gorm:"size:64;not null"`
}

const (
	BotStatusPresent = "present"
	BotStatusLeft    = "left"

	AdminTypeOwner = "owner"
	AdminTypeAdmin = "admin"

	AllowlistSourceApproved   = "approved"
	AllowlistSourceManual     = "manual"
	AllowlistSourceModeSwitch = "mode_switch"

	AdmissionPending  = "pending"
	AdmissionRejected = "rejected"

	SettingAccessMode = "instance_access_mode"

	AccessModeOpen      = "open"
	AccessModeAllowlist = "allowlist"
)

type Group struct {
	ID             int64  `gorm:"primaryKey;autoIncrement"`
	ChatID         int64  `gorm:"not null;uniqueIndex"`
	Title          string `gorm:"size:255;not null"`
	Type           string `gorm:"size:16;not null"`
	BotStatus      string `gorm:"size:8;not null;index:idx_groups_sweep,priority:1"`
	AddedByID      *int64
	AddedByName    *string   `gorm:"size:256"`
	JoinedAt       time.Time `gorm:"not null"`
	LeftAt         *time.Time
	AdminsSyncedAt *time.Time `gorm:"index:idx_groups_sweep,priority:2"`
	CreatedAt      time.Time  `gorm:"not null"`
	UpdatedAt      time.Time  `gorm:"not null"`
}

type GroupAdmin struct {
	GroupID     int64  `gorm:"primaryKey;autoIncrement:false"`
	Group       Group  `gorm:"constraint:OnDelete:CASCADE"`
	TelegramID  int64  `gorm:"primaryKey;autoIncrement:false;index"`
	AdminType   string `gorm:"size:8;not null"`
	DisplayName string `gorm:"size:256;not null"`
}

type GroupAllowlistEntry struct {
	ChatID    int64     `gorm:"primaryKey;autoIncrement:false"`
	Title     *string   `gorm:"size:255"`
	Source    string    `gorm:"size:16;not null"`
	CreatedBy int64     `gorm:"not null"`
	CreatedAt time.Time `gorm:"not null"`
}

func (GroupAllowlistEntry) TableName() string { return "group_allowlist" }

type AdmissionRequest struct {
	ChatID      int64  `gorm:"primaryKey;autoIncrement:false"`
	Title       string `gorm:"size:255;not null"`
	AddedByID   *int64
	AddedByName *string   `gorm:"size:256"`
	FirstSeenAt time.Time `gorm:"not null"`
	LastSeenAt  time.Time `gorm:"not null"`
	Count       int       `gorm:"not null"`
	Status      string    `gorm:"size:8;not null;index"`
	DecidedBy   *int64
	DecidedAt   *time.Time
}

type InstanceSetting struct {
	Key       string `gorm:"primaryKey;size:64"`
	Value     string `gorm:"not null"`
	UpdatedBy *int64
	UpdatedAt time.Time `gorm:"not null"`
}
