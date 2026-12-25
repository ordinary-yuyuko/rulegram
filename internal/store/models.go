package store

import "time"

type User struct {
	ID           int64      `gorm:"primaryKey;autoIncrement"`
	TelegramID   int64      `gorm:"not null;uniqueIndex"`
	Username     *string    `gorm:"size:64"`
	DisplayName  string     `gorm:"size:256;not null"`
	LanguageCode *string    `gorm:"size:16"`
	FirstLoginAt time.Time  `gorm:"not null"`
	LastLoginAt  time.Time  `gorm:"not null"`
	LastUsedAt   *time.Time `gorm:"column:last_used_at"`
	CreatedAt    time.Time  `gorm:"not null"`
	UpdatedAt    time.Time  `gorm:"not null"`
	BotLimit     *int       `gorm:"column:bot_limit"`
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
	BlueprintLimit        *int `gorm:"column:blueprint_limit"`
	LLMUpstreamLimit      *int `gorm:"column:llm_upstream_limit"`

	DeleteServiceMessages string `gorm:"type:text;not null;default:'[]'"`
	MuteChannelAsBan      bool   `gorm:"not null;default:false"`

	GrantReferences      *bool `gorm:"column:grant_references"`
	GrantPublicPages     *bool `gorm:"column:grant_public_pages"`
	GrantImages          *bool `gorm:"column:grant_images"`
	GrantPersonalChannel *bool `gorm:"column:grant_personal_channel"`
	GrantImageStorage    *bool `gorm:"column:grant_image_storage"`

	LookupBudgetCount  *int `gorm:"column:lookup_budget_count"`
	LookupBudgetWindow *int `gorm:"column:lookup_budget_window_seconds"`

	RetentionCapRecords *int       `gorm:"column:retention_cap_records"`
	RetentionCapDays    *int       `gorm:"column:retention_cap_days"`
	RetentionRecords    *int       `gorm:"column:retention_records"`
	RetentionDays       *int       `gorm:"column:retention_days"`
	PurgedAt            *time.Time `gorm:"column:purged_at"`

	RecordExportDelegation bool `gorm:"not null;default:false"`

	KVItemLimit *int `gorm:"column:kv_item_limit"`
	KVRate      *int `gorm:"column:kv_rate"`
	KVBurst     *int `gorm:"column:kv_burst"`
	KVDisabled  bool `gorm:"column:kv_disabled;not null;default:false"`

	ServiceBotKind       string     `gorm:"size:8;not null;default:''"`
	ServiceBotID         *int64     `gorm:"column:service_bot_id"`
	ServiceBotEpoch      int64      `gorm:"not null;default:0"`
	UnboundReason        *string    `gorm:"size:32"`
	UnboundAt            *time.Time `gorm:"column:unbound_at"`
	ServiceBotDownSince  *time.Time `gorm:"column:service_bot_down_since"`
	InstanceBotGrant     *bool      `gorm:"column:instance_bot_grant"`
	ServiceBotDelegation bool       `gorm:"not null;default:false"`
	SendNodesDelegation  bool       `gorm:"not null;default:false"`
}

const (
	ServiceBotKindInstance = "instance"
	ServiceBotKindUser     = "user"
	ServiceBotKindNone     = "none"
)

type ServiceBotRef struct {
	Kind  string
	BotID int64
}

const (
	UserBotTokenOK      = "ok"
	UserBotTokenInvalid = "invalid"
)

type UserBotSeq struct {
	ID       int64 `gorm:"primaryKey;autoIncrement:false"`
	TokenRev int64 `gorm:"not null;default:0"`
}

func (UserBotSeq) TableName() string { return "user_bot_seq" }

type UserBot struct {
	BotID            int64      `gorm:"primaryKey;autoIncrement:false"`
	OwnerTgID        int64      `gorm:"column:owner_tg_id;not null;index"`
	Username         string     `gorm:"size:64;not null"`
	Name             string     `gorm:"size:256;not null"`
	TokenCiphertext  []byte     `gorm:"column:token_ciphertext" json:"-"`
	TokenRev         int64      `gorm:"not null"`
	TokenState       string     `gorm:"size:8;not null"`
	TokenInvalidAt   *time.Time `gorm:"column:token_invalid_at"`
	OccupiedSince    *time.Time `gorm:"column:occupied_since"`
	ReadsAllMessages bool       `gorm:"not null"`
	RegisteredAt     time.Time  `gorm:"not null"`
	IdleSince        *time.Time `gorm:"column:idle_since"`

	Chats  []UserBotChat  `gorm:"foreignKey:BotID;references:BotID;constraint:OnDelete:CASCADE" json:"-"`
	Grants []UserBotGrant `gorm:"foreignKey:BotID;references:BotID;constraint:OnDelete:CASCADE" json:"-"`
}

type UserBotChat struct {
	BotID   int64      `gorm:"primaryKey;autoIncrement:false"`
	ChatID  int64      `gorm:"primaryKey;autoIncrement:false;index"`
	Status  string     `gorm:"size:8;not null"`
	IsAdmin bool       `gorm:"not null"`
	Title   string     `gorm:"size:255;not null"`
	Type    string     `gorm:"size:16;not null"`
	SeenAt  time.Time  `gorm:"not null"`
	LeftAt  *time.Time `gorm:"column:left_at"`
}

type UserBotGrant struct {
	BotID         int64      `gorm:"primaryKey;autoIncrement:false"`
	GroupID       int64      `gorm:"primaryKey;autoIncrement:false;index"`
	Group         Group      `gorm:"constraint:OnDelete:CASCADE" json:"-"`
	Allowed       bool       `gorm:"not null"`
	OwnerWasAdmin bool       `gorm:"not null"`
	AutoOffReason *string    `gorm:"size:32"`
	AutoOffAt     *time.Time `gorm:"column:auto_off_at"`
	ChangedBy     *int64     `gorm:"column:changed_by"`
	ChangedAt     time.Time  `gorm:"not null"`
}

type UserBotBlock struct {
	BotID     int64     `gorm:"primaryKey;autoIncrement:false"`
	BlockedBy int64     `gorm:"not null"`
	BlockedAt time.Time `gorm:"not null"`
}

type BotRegistrant struct {
	TgID     int64      `gorm:"column:tg_id;primaryKey;autoIncrement:false"`
	Banned   bool       `gorm:"not null;default:false"`
	BannedBy *int64     `gorm:"column:banned_by"`
	BannedAt *time.Time `gorm:"column:banned_at"`
	RegDay   string     `gorm:"size:10;not null;default:''"`
	RegCount int        `gorm:"not null;default:0"`
}

type GroupAdmin struct {
	GroupID     int64   `gorm:"primaryKey;autoIncrement:false"`
	Group       Group   `gorm:"constraint:OnDelete:CASCADE"`
	TelegramID  int64   `gorm:"primaryKey;autoIncrement:false;index"`
	AdminType   string  `gorm:"size:8;not null"`
	DisplayName string  `gorm:"size:256;not null"`
	Username    *string `gorm:"size:64"`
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

	ProtocolOpenRouterLLM       = "openrouter-llm"
	ProtocolOpenRouterDecisions = "openrouter-decisions"

	LLMUpstreamKindPlatform = "platform"
	LLMUpstreamKindGroup    = "group"

	OutcomeOK       = "ok"
	OutcomeCanceled = "canceled"

	SettingSecretsCheck          = "secrets.check"
	SettingGroupLLMUpstreamLimit = "llm_upstreams.group_limit"
	SettingProgramIdentity       = "llm_upstreams.program_identity"
	SettingGroupCustomBaseURL    = "llm_upstreams.group_custom_base_url"
	SettingGroupProxy            = "llm_upstreams.group_proxy"

	DefaultGroupLLMUpstreamLimit = 10
)

type LLMUpstream struct {
	ID             int64  `gorm:"primaryKey;autoIncrement"`
	Name           string `gorm:"size:64;not null;uniqueIndex"`
	Protocol       string `gorm:"size:32;not null"`
	BaseURL        string `gorm:"size:512;not null"`
	Enabled        bool   `gorm:"not null"`
	KeyCiphertext  []byte
	KeyLast4       *string `gorm:"size:4"`
	AllowImages    bool    `gorm:"not null;default:false"`
	TimeoutMS      *int64  `gorm:"column:timeout_ms"`
	MaxRetries     *int
	RetryBackoffMS *int64 `gorm:"column:retry_backoff_ms"`
	MaxConcurrency *int
	PerMinute      *int
	QuotaUnit      *string `gorm:"size:8"`
	QuotaPeriod    *string `gorm:"size:8"`
	QuotaLimit     *int64
	// For the tokens unit the limit is split per kind and QuotaLimit stays null; -1 means that kind is unlimited.
	QuotaInputTokens  *int64
	QuotaOutputTokens *int64
	QuotaCacheTokens  *int64
	Rev               int64     `gorm:"not null;default:0"`
	CreatedBy         int64     `gorm:"not null"`
	UpdatedBy         int64     `gorm:"not null"`
	CreatedAt         time.Time `gorm:"not null"`
	UpdatedAt         time.Time `gorm:"not null"`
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

// TemplateID is nil for one the group built with its own Protocol and BaseURL instead of a template.
type GroupLLMUpstream struct {
	ID             int64                `gorm:"primaryKey;autoIncrement"`
	GroupID        int64                `gorm:"not null;uniqueIndex:idx_group_llm_upstreams_name,priority:1"`
	Group          Group                `gorm:"constraint:OnDelete:CASCADE"`
	TemplateID     *int64               `gorm:"index"`
	Template       *LLMUpstreamTemplate `gorm:"foreignKey:TemplateID;constraint:OnDelete:RESTRICT"`
	Protocol       *string              `gorm:"size:32"`
	BaseURL        *string              `gorm:"column:base_url;size:512"`
	Name           string               `gorm:"size:64;not null;uniqueIndex:idx_group_llm_upstreams_name,priority:2"`
	KeyCiphertext  []byte               `gorm:"not null"`
	KeyLast4       *string              `gorm:"size:4"`
	AllowImages    bool                 `gorm:"not null;default:false"`
	TimeoutMS      *int64               `gorm:"column:timeout_ms"`
	MaxRetries     *int
	RetryBackoffMS *int64    `gorm:"column:retry_backoff_ms"`
	CreatedBy      int64     `gorm:"not null"`
	UpdatedBy      int64     `gorm:"not null"`
	CreatedAt      time.Time `gorm:"not null"`
	UpdatedAt      time.Time `gorm:"not null"`
}

type LLMUpstreamGroupQuota struct {
	LLMUpstreamID     int64       `gorm:"primaryKey;autoIncrement:false"`
	LLMUpstream       LLMUpstream `gorm:"constraint:OnDelete:CASCADE"`
	GroupID           int64       `gorm:"primaryKey;autoIncrement:false;index:idx_llm_upstream_group_quotas_group"`
	Group             Group       `gorm:"constraint:OnDelete:CASCADE"`
	QuotaUnit         *string     `gorm:"size:8"`
	QuotaPeriod       *string     `gorm:"size:8"`
	QuotaLimit        *int64
	QuotaInputTokens  *int64
	QuotaOutputTokens *int64
	QuotaCacheTokens  *int64
	UpdatedBy         int64     `gorm:"not null"`
	UpdatedAt         time.Time `gorm:"not null"`
}

func (LLMUpstreamGroupQuota) TableName() string { return "llm_upstream_group_quotas" }

type UsageRecord struct {
	ID              int64     `gorm:"primaryKey;autoIncrement"`
	At              time.Time `gorm:"not null;index:idx_usage_llm_upstream,priority:3;index:idx_usage_group,priority:2;index:idx_usage_quota,priority:4;index:idx_usage_at"`
	GroupID         int64     `gorm:"not null;index:idx_usage_group,priority:1;index:idx_usage_quota,priority:1"`
	LLMUpstreamKind string    `gorm:"size:8;not null;index:idx_usage_llm_upstream,priority:1;index:idx_usage_quota,priority:2"`
	LLMUpstreamID   int64     `gorm:"not null;index:idx_usage_llm_upstream,priority:2;index:idx_usage_quota,priority:3"`
	RequestedModel  string    `gorm:"size:200;not null"`
	ResponseModel   *string   `gorm:"size:200"`
	KeyType         string    `gorm:"size:8;not null"`
	InputTokens     *int64
	OutputTokens    *int64
	CacheTokens     *int64
	DurationMS      int64  `gorm:"column:duration_ms;not null"`
	Outcome         string `gorm:"size:16;not null"`
	UpstreamStatus  *int
	TaskRef         *string `gorm:"size:64"`
	Source          string  `gorm:"size:16;not null;default:blueprint"`
}

const (
	EventMessage    = "message"
	EventMemberJoin = "member_join"

	OnFailureContinue = "continue"
	OnFailureStop     = "stop"

	TriggerAuto = "auto"

	SettingBlueprintGroupLimit = "blueprints.group_limit"
	DefaultBlueprintGroupLimit = 10

	SettingProfileTTLPrefix = "profiles.ttl."
)

type BlueprintFolder struct {
	ID       int64  `gorm:"primaryKey;autoIncrement"`
	GroupID  int64  `gorm:"not null;uniqueIndex:idx_blueprint_folders_name,priority:1;uniqueIndex:idx_blueprint_folders_default,priority:1;index:idx_blueprint_folders_position,priority:1"`
	Group    Group  `gorm:"constraint:OnDelete:CASCADE"`
	Name     string `gorm:"size:32;not null;uniqueIndex:idx_blueprint_folders_name,priority:2"`
	Position int    `gorm:"not null;index:idx_blueprint_folders_position,priority:2"`
	Enabled  bool   `gorm:"not null;default:true"`
	// 不可空的布尔建唯一索引，一个群就只能有一个 false，也就是只能有一个非默认的蓝图组；
	// 所以非默认存 NULL（唯一索引里多个 NULL 互不冲突），不要改成 bool
	IsDefault *bool     `gorm:"uniqueIndex:idx_blueprint_folders_default,priority:2"`
	CreatedBy int64     `gorm:"not null"`
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

type Blueprint struct {
	ID             int64           `gorm:"primaryKey;autoIncrement"`
	GroupID        int64           `gorm:"not null;uniqueIndex:idx_blueprints_name,priority:1;index:idx_blueprints_event,priority:1"`
	Group          Group           `gorm:"constraint:OnDelete:CASCADE"`
	FolderID       int64           `gorm:"not null;index:idx_blueprints_folder,priority:1"`
	Folder         BlueprintFolder `gorm:"foreignKey:FolderID"`
	Position       int             `gorm:"not null;index:idx_blueprints_folder,priority:2"`
	Name           string          `gorm:"size:32;not null;uniqueIndex:idx_blueprints_name,priority:2"`
	Description    string          `gorm:"type:text;not null;default:''"`
	Event          string          `gorm:"size:16;not null;index:idx_blueprints_event,priority:2"`
	Enabled        bool            `gorm:"not null;index:idx_blueprints_event,priority:3"`
	OnFailure      string          `gorm:"size:8;not null;default:continue"`
	DebugUntil     *time.Time
	CurrentVersion int       `gorm:"not null"`
	SourceConfig   string    `gorm:"type:text;not null"`
	CreatedBy      int64     `gorm:"not null"`
	CreatedAt      time.Time `gorm:"not null"`
	UpdatedAt      time.Time `gorm:"not null"`
}

type BlueprintVersion struct {
	ID          int64      `gorm:"primaryKey;autoIncrement"`
	BlueprintID int64      `gorm:"not null;uniqueIndex:idx_blueprint_versions_version,priority:1"`
	GroupID     int64      `gorm:"not null;index:idx_blueprint_versions_gc,priority:1"`
	Group       Group      `gorm:"constraint:OnDelete:CASCADE"`
	Version     int        `gorm:"not null;uniqueIndex:idx_blueprint_versions_version,priority:2"`
	Graph       string     `gorm:"type:text;not null"`
	SavedBy     int64      `gorm:"not null"`
	SavedAt     time.Time  `gorm:"not null"`
	ReplacedAt  *time.Time `gorm:"index:idx_blueprint_versions_gc,priority:2"`

	PendingSendNodes string `gorm:"type:text;not null;default:'[]'"`
}

type ExecutionRecord struct {
	ID            int64     `gorm:"primaryKey;autoIncrement;index:idx_execution_records_group,priority:2;index:idx_execution_records_blueprint,priority:3;index:idx_execution_records_event,priority:3"`
	CreatedAt     time.Time `gorm:"not null"`
	GroupID       int64     `gorm:"not null;index:idx_execution_records_group,priority:1;index:idx_execution_records_blueprint,priority:1;index:idx_execution_records_event,priority:1;index:idx_execution_records_task,priority:1"`
	Group         Group     `gorm:"constraint:OnDelete:CASCADE"`
	BlueprintID   int64     `gorm:"not null;index:idx_execution_records_blueprint,priority:2"`
	BlueprintName string    `gorm:"size:32;not null"`
	// 不级联：版本 GC 和新写入的记录撞上时，要让删除失败，而不是删掉版本留下指向空处的记录。
	// NO ACTION 在语句结束时才检查，删群时记录已一并级联删掉，不会被它挡住
	VersionID    int64            `gorm:"not null;index"`
	Version      BlueprintVersion `gorm:"foreignKey:VersionID"`
	Event        string           `gorm:"size:16;not null;index:idx_execution_records_event,priority:2"`
	Trigger      string           `gorm:"size:8;not null"`
	TriggeredBy  *int64
	Edited       bool `gorm:"not null"`
	TgMessageID  *int64
	SubjectTgID  *int64
	TaskID       string `gorm:"size:64;not null;index:idx_execution_records_task,priority:2"`
	Summary      string `gorm:"type:text;not null"`
	Trace        string `gorm:"type:text;not null"`
	BotID        *int64
	BotOwnerTgID *int64
}

type ExecutionRecordLabel struct {
	RecordID int64           `gorm:"primaryKey;autoIncrement:false;index:idx_record_labels_group,priority:3"`
	Record   ExecutionRecord `gorm:"foreignKey:RecordID;constraint:OnDelete:CASCADE"`
	GroupID  int64           `gorm:"not null;index:idx_record_labels_group,priority:1"`
	Label    string          `gorm:"size:32;primaryKey;index:idx_record_labels_group,priority:2"`
	Position int16           `gorm:"type:smallint;not null"`
}

type PoolImage struct {
	Key    string    `gorm:"column:image_key;size:70;primaryKey"`
	Bytes  int64     `gorm:"not null"`
	Width  int       `gorm:"not null"`
	Height int       `gorm:"not null"`
	Paired bool      `gorm:"not null"`
	PutAt  time.Time `gorm:"not null;index:idx_pool_images_put"`
}

func (PoolImage) TableName() string { return "pool_images" }

type ImageRef struct {
	ID        int64            `gorm:"primaryKey;autoIncrement"`
	GroupID   int64            `gorm:"not null;index:idx_pool_image_refs_group_key,priority:1"`
	Group     Group            `gorm:"constraint:OnDelete:CASCADE"`
	Key       string           `gorm:"column:image_key;size:70;not null;index:idx_pool_image_refs_group_key,priority:2;index:idx_pool_image_refs_key,priority:1"`
	Strong    bool             `gorm:"not null;index:idx_pool_image_refs_key,priority:2"`
	RecordID  *int64           `gorm:"index"`
	Record    *ExecutionRecord `gorm:"foreignKey:RecordID;constraint:OnDelete:CASCADE"`
	ExpiresAt *time.Time       `gorm:"index:idx_pool_image_refs_expires"`
}

func (ImageRef) TableName() string { return "pool_image_refs" }

type OversizeMark struct {
	FileUniqueID string    `gorm:"size:64;primaryKey"`
	ExpiresAt    time.Time `gorm:"not null;index:idx_pool_oversize_expires"`
}

func (OversizeMark) TableName() string { return "pool_oversize_marks" }

const (
	ActionSourceBlueprint    = "blueprint"
	ActionSourceGroupSetting = "group_setting"

	ActionResultOK          = "ok"
	ActionResultFailed      = "failed"
	ActionResultUndelivered = "undelivered"
	ActionResultRateLimited = "rate_limited"
)

type ActionLog struct {
	ID            int64     `gorm:"primaryKey;autoIncrement;index:idx_action_logs_group,priority:2;index:idx_action_logs_action,priority:3;index:idx_action_logs_result,priority:3;index:idx_action_logs_permission,priority:3"`
	CreatedAt     time.Time `gorm:"not null"`
	GroupID       int64     `gorm:"not null;index:idx_action_logs_group,priority:1;index:idx_action_logs_action,priority:1;index:idx_action_logs_result,priority:1;index:idx_action_logs_permission,priority:1"`
	Group         Group     `gorm:"constraint:OnDelete:CASCADE"`
	Source        string    `gorm:"size:16;not null"`
	BlueprintID   *int64
	BlueprintName *string `gorm:"size:32"`
	Version       *int
	NodeID        *string `gorm:"type:text"`
	NodeName      *string `gorm:"type:text"`
	TaskID        *string `gorm:"size:64"`
	Action        string  `gorm:"size:32;not null;index:idx_action_logs_action,priority:2"`
	TargetTgID    *int64
	TargetName    *string `gorm:"size:256"`
	TgMessageID   *int64
	Result        string  `gorm:"size:16;not null;index:idx_action_logs_result,priority:2"`
	Reason        *string `gorm:"size:32"`
	Permission    bool    `gorm:"not null;index:idx_action_logs_permission,priority:2"`
	Detail        string  `gorm:"type:text;not null;default:'{}'"`
	BotID         *int64
	BotOwnerTgID  *int64
}

const (
	RecordExportQueued   = "queued"
	RecordExportRunning  = "running"
	RecordExportReady    = "ready"
	RecordExportExpired  = "expired"
	RecordExportDeleted  = "deleted"
	RecordExportFailed   = "failed"
	RecordExportCanceled = "canceled"

	RecordExportTooLarge   = "too_large"
	RecordExportEmpty      = "empty"
	RecordExportUnreadable = "unreadable"
	RecordExportSystem     = "system"
)

type RecordExport struct {
	ID int64 `gorm:"primaryKey;autoIncrement;index:idx_record_exports_group,priority:2;index:idx_record_exports_status,priority:2"`
	// 不能补外键：群迁移合并会真的删掉一行群，级联会把存储后端上文件的位置一起删掉，文件就再也清不掉
	GroupID           int64 `gorm:"not null;index:idx_record_exports_group,priority:1"`
	SubmittedBy       *int64
	SubmittedByName   string    `gorm:"size:256;not null;default:''"`
	SubmittedAt       time.Time `gorm:"not null"`
	Filter            string    `gorm:"type:text;not null"`
	MaxRecordID       int64     `gorm:"not null"`
	LimitMode         string    `gorm:"size:8;not null"`
	LimitN            int       `gorm:"not null"`
	WithImages        bool      `gorm:"not null"`
	Redaction         *string   `gorm:"type:text"`
	Status            string    `gorm:"size:8;not null;index:idx_record_exports_status,priority:1"`
	FailReason        string    `gorm:"size:16;not null;default:''"`
	CountsTowardLimit bool      `gorm:"not null"`
	Generation        int64     `gorm:"not null;default:0"`
	AttemptNo         int       `gorm:"not null;default:0"`
	FailureCount      int       `gorm:"not null;default:0"`
	StartedAt         *time.Time
	AttemptEndedAt    *time.Time
	ClosedAt          *time.Time
	MatchedCount      int64  `gorm:"not null"`
	ProgressRecords   int64  `gorm:"not null;default:0"`
	RecordCount       int64  `gorm:"not null;default:0"`
	SkippedRecords    int64  `gorm:"not null;default:0"`
	ImageCount        int64  `gorm:"not null;default:0"`
	SkippedImages     int64  `gorm:"not null;default:0"`
	SizeBytes         int64  `gorm:"not null;default:0"`
	BackendID         string `gorm:"size:32;not null;default:''"`
	ObjectToken       string `gorm:"size:32;not null;default:''"`
	PublishedAttempt  int    `gorm:"not null;default:0"`
	ExpiresAt         *time.Time
	CleanupDueAt      *time.Time `gorm:"index:idx_record_exports_cleanup"`
	Purge             bool       `gorm:"not null;default:false"`
}

type RecordExportScheduler struct {
	ID               int64  `gorm:"primaryKey;autoIncrement:false"`
	Generation       int64  `gorm:"not null"`
	Owner            string `gorm:"size:32;not null;default:''"`
	LeaseUntil       *time.Time
	LastBatchEndedAt *time.Time
}

func (RecordExportScheduler) TableName() string { return "record_export_scheduler" }

type GroupKVStats struct {
	GroupID int64 `gorm:"primaryKey;autoIncrement:false"`
	Group   Group `gorm:"constraint:OnDelete:CASCADE"`
	Items   int64 `gorm:"not null;default:0"`
	Rev     int64 `gorm:"not null;default:0"`

	// 键表、成员表的外键指向计数表而不是 groups：指向 groups 的话，写命令拿着计数行等群行，
	// 离群删除拿着群行等计数行，会互等。计数行自己指向 groups 的外键躲不开，所以离群删除要先锁计数行再锁群行。
	Keys    []GroupKVKey  `gorm:"foreignKey:GroupID;references:GroupID;constraint:OnDelete:CASCADE"`
	Members []GroupKVItem `gorm:"foreignKey:GroupID;references:GroupID;constraint:OnDelete:CASCADE"`
}

func (GroupKVStats) TableName() string { return "group_kv_stats" }

type GroupKVKey struct {
	GroupID   int64  `gorm:"primaryKey;autoIncrement:false;index:idx_group_kv_keys_expiry,priority:1"`
	Name      []byte `gorm:"primaryKey"`
	Type      string `gorm:"size:8;not null"`
	Value     []byte
	Items     int64      `gorm:"not null"`
	ExpiresAt *time.Time `gorm:"index:idx_group_kv_keys_expiry,priority:2"`
}

func (GroupKVKey) TableName() string { return "group_kv_keys" }

type GroupKVItem struct {
	GroupID int64  `gorm:"primaryKey;autoIncrement:false"`
	Name    []byte `gorm:"primaryKey"`
	// PostgreSQL 一条索引项最多约 2.7 KB，4 KB 的成员放不进主键，所以主键里放它的 SHA-256。
	FieldHash []byte `gorm:"primaryKey;size:32"`
	Field     []byte `gorm:"not null"`
	Value     []byte
}

func (GroupKVItem) TableName() string { return "group_kv_items" }
