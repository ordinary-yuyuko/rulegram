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

	LLMUpstreamDelegation bool `gorm:"not null;default:false"`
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

const (
	ProtocolJev       = "jev"
	ProtocolOpenAI    = "openai-compatible"
	ProtocolAnthropic = "anthropic-compatible"

	LLMUpstreamKindPlatform = "platform"
	LLMUpstreamKindGroup    = "group"

	OutcomeOK       = "ok"
	OutcomeCanceled = "canceled"

	SettingSecretsCheck          = "secrets.check"
	SettingGroupLLMUpstreamLimit = "llm_upstreams.group_limit"

	DefaultGroupLLMUpstreamLimit = 10
)

type LLMUpstream struct {
	ID            int64  `gorm:"primaryKey;autoIncrement"`
	Name          string `gorm:"size:64;not null;uniqueIndex"`
	Protocol      string `gorm:"size:32;not null"`
	BaseURL       string `gorm:"size:512;not null"`
	Enabled       bool   `gorm:"not null"`
	KeyCiphertext []byte
	KeyLast4      *string   `gorm:"size:4"`
	Rev           int64     `gorm:"not null;default:0"`
	CreatedBy     int64     `gorm:"not null"`
	UpdatedBy     int64     `gorm:"not null"`
	CreatedAt     time.Time `gorm:"not null"`
	UpdatedAt     time.Time `gorm:"not null"`
}

type LLMUpstreamPreset struct {
	ID            int64       `gorm:"primaryKey;autoIncrement"`
	LLMUpstreamID int64       `gorm:"not null;uniqueIndex:idx_llm_upstream_presets_name,priority:1"`
	LLMUpstream   LLMUpstream `gorm:"constraint:OnDelete:CASCADE"`
	DisplayName   string      `gorm:"size:64;not null;uniqueIndex:idx_llm_upstream_presets_name,priority:2"`
	ModelID       string      `gorm:"size:200;not null"`
	ExtraParams   string      `gorm:"type:text;not null"`
	CreatedBy     int64       `gorm:"not null"`
	CreatedAt     time.Time   `gorm:"not null"`
	UpdatedAt     time.Time   `gorm:"not null"`
}

type LLMUpstreamTemplate struct {
	ID        int64     `gorm:"primaryKey;autoIncrement"`
	Name      string    `gorm:"size:64;not null;uniqueIndex"`
	Protocol  string    `gorm:"size:32;not null"`
	BaseURL   string    `gorm:"size:512;not null"`
	Enabled   bool      `gorm:"not null"`
	CreatedBy int64     `gorm:"not null"`
	UpdatedBy int64     `gorm:"not null"`
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

type GroupLLMUpstream struct {
	ID            int64               `gorm:"primaryKey;autoIncrement"`
	GroupID       int64               `gorm:"not null;uniqueIndex:idx_group_llm_upstreams_name,priority:1"`
	Group         Group               `gorm:"constraint:OnDelete:CASCADE"`
	TemplateID    int64               `gorm:"not null;index"`
	Template      LLMUpstreamTemplate `gorm:"foreignKey:TemplateID;constraint:OnDelete:RESTRICT"`
	Name          string              `gorm:"size:64;not null;uniqueIndex:idx_group_llm_upstreams_name,priority:2"`
	KeyCiphertext []byte              `gorm:"not null"`
	KeyLast4      *string             `gorm:"size:4"`
	CreatedBy     int64               `gorm:"not null"`
	UpdatedBy     int64               `gorm:"not null"`
	CreatedAt     time.Time           `gorm:"not null"`
	UpdatedAt     time.Time           `gorm:"not null"`
}

type UsageRecord struct {
	ID              int64     `gorm:"primaryKey;autoIncrement"`
	At              time.Time `gorm:"not null;index:idx_usage_llm_upstream,priority:3;index:idx_usage_group,priority:2"`
	GroupID         int64     `gorm:"not null;index:idx_usage_group,priority:1"`
	LLMUpstreamKind string    `gorm:"size:8;not null;index:idx_usage_llm_upstream,priority:1"`
	LLMUpstreamID   int64     `gorm:"not null;index:idx_usage_llm_upstream,priority:2"`
	RequestedModel  string    `gorm:"size:200;not null"`
	ResponseModel   *string   `gorm:"size:200"`
	KeyType         string    `gorm:"size:8;not null"`
	InputTokens     *int64
	OutputTokens    *int64
	DurationMS      int64  `gorm:"column:duration_ms;not null"`
	Outcome         string `gorm:"size:16;not null"`
	UpstreamStatus  *int
	TaskRef         *string `gorm:"size:64"`
}
