package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"

	"github.com/madousho-ai/rulegram/internal/config"
)

const sqliteParams = "_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL&_foreign_keys=on"

func Open(cfg config.Database) (*gorm.DB, error) {
	gcfg := &gorm.Config{
		SkipDefaultTransaction: true,
		TranslateError:         true,
		NowFunc:                func() time.Time { return time.Now().UTC() },
		Logger:                 logger.Default.LogMode(logger.Silent),
	}
	var (
		db  *gorm.DB
		err error
	)
	switch cfg.Driver {
	case "sqlite":
		dsn := cfg.DSN
		if err := ensureSQLiteDir(dsn); err != nil {
			return nil, err
		}
		if strings.Contains(dsn, "?") {
			dsn += "&" + sqliteParams
		} else {
			dsn += "?" + sqliteParams
		}
		db, err = gorm.Open(sqlite.Open(dsn), gcfg)
	case "postgres":
		db, err = gorm.Open(postgres.Open(cfg.DSN), gcfg)
	default:
		return nil, fmt.Errorf("unsupported database driver %q", cfg.Driver)
	}
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	if cfg.Driver == "sqlite" {
		// SQLite allows a single writer; with more than one connection concurrent writes fail with SQLITE_BUSY,
		// so all access is serialized through one connection.
		sqlDB.SetMaxOpenConns(1)
	} else {
		sqlDB.SetMaxOpenConns(20)
		sqlDB.SetMaxIdleConns(5)
		sqlDB.SetConnMaxLifetime(30 * time.Minute)
	}
	// Not redundant cleanup: AutoMigrate never drops tables, and a leftover image_refs would keep its cascading
	// foreign key to execution_records.
	for _, table := range []string{"image_refs", "stored_images"} {
		if err := db.Migrator().DropTable(table); err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("drop table %s: %w", table, err)
		}
	}
	if err := db.AutoMigrate(&User{}, &Session{}, &Group{}, &GroupAdmin{}, &GroupAllowlistEntry{}, &AdmissionRequest{}, &InstanceSetting{},
		&LLMUpstream{}, &LLMUpstreamPreset{}, &LLMUpstreamTemplate{}, &GroupLLMUpstream{}, &LLMUpstreamGroupQuota{}, &UsageRecord{},
		&BlueprintFolder{}, &Blueprint{}, &BlueprintVersion{}, &ExecutionRecord{}, &ActionLog{},
		&ExecutionRecordLabel{}, &PoolImage{}, &ImageRef{}, &OversizeMark{}, &RecordExport{}, &RecordExportScheduler{},
		&GroupKVStats{}, &GroupKVKey{}, &GroupKVItem{},
		&UserBotSeq{}, &UserBot{}, &UserBotChat{}, &UserBotGrant{}, &UserBotBlock{}, &BotRegistrant{}); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("migrate database: %w", err)
	}
	if err := migrateTokenQuotas(db); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	if err := migrateUserLastUsed(db); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	if err := seed(db); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return db, nil
}

// Token quotas used to be one total in quota_limit. Such rows get that total as both the input and output limit,
// with cache unlimited; group exceptions with limit 0 mean quota_zero and are left alone.
func migrateTokenQuotas(db *gorm.DB) error {
	for _, t := range []struct{ table, cond string }{
		{"llm_upstreams", "quota_limit IS NOT NULL"},
		{"llm_upstream_group_quotas", "quota_limit > 0"},
	} {
		err := db.Exec("UPDATE " + t.table + " SET quota_input_tokens = quota_limit, quota_output_tokens = quota_limit, quota_cache_tokens = -1, quota_limit = NULL " +
			"WHERE quota_unit = 'tokens' AND quota_input_tokens IS NULL AND " + t.cond).Error
		if err != nil {
			return fmt.Errorf("migrate token quotas of %s: %w", t.table, err)
		}
	}
	return nil
}

func migrateUserLastUsed(db *gorm.DB) error {
	if err := db.Exec("UPDATE users SET last_used_at = last_login_at WHERE last_used_at IS NULL").Error; err != nil {
		return fmt.Errorf("backfill users.last_used_at: %w", err)
	}
	return nil
}

var DefaultTemplates = []LLMUpstreamTemplate{
	{Name: "OpenAI", Protocol: ProtocolOpenAI, BaseURL: "https://api.openai.com/v1"},
	{Name: "DeepSeek", Protocol: ProtocolOpenAI, BaseURL: "https://api.deepseek.com"},
	{Name: "Claude", Protocol: ProtocolAnthropic, BaseURL: "https://api.anthropic.com"},
	{Name: "JEV/Decision", Protocol: ProtocolJev, BaseURL: "https://api.typesafe.ai"},
	{Name: "OpenRouter", Protocol: ProtocolOpenRouterLLM, BaseURL: "https://openrouter.ai/api/v1"},
	{Name: "OpenRouter Decisions", Protocol: ProtocolOpenRouterDecisions, BaseURL: "https://openrouter.ai/api/v1"},
}

func seed(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		// 进群和切换实例准入模式的事务都靠锁住这一行互斥，所以它必须一开始就在
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&RecordExportScheduler{ID: 1}).Error; err != nil {
			return fmt.Errorf("seed record export scheduler: %w", err)
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&UserBotSeq{ID: 1}).Error; err != nil {
			return fmt.Errorf("seed user bot seq: %w", err)
		}
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&InstanceSetting{Key: SettingAccessMode, Value: AccessModeOpen, UpdatedAt: now})
		if res.Error != nil {
			return fmt.Errorf("seed instance settings: %w", res.Error)
		}
		// 这一行是这次才插进去的，才算新库。默认模板只在新库里建一次：Root 删掉的模板重启后不能再冒出来
		if res.RowsAffected == 0 {
			return nil
		}
		tpls := make([]LLMUpstreamTemplate, len(DefaultTemplates))
		for i, t := range DefaultTemplates {
			t.Enabled, t.CreatedAt, t.UpdatedAt = true, now, now
			tpls[i] = t
		}
		if err := tx.Create(&tpls).Error; err != nil {
			return fmt.Errorf("seed LLM upstream templates: %w", err)
		}
		return nil
	})
}

// SQLite 只会建库文件，不会建目录；默认 dsn 是 data/rulegram.db，干净的 checkout 里没有 data/
func ensureSQLiteDir(dsn string) error {
	path, _, _ := strings.Cut(strings.TrimPrefix(dsn, "file:"), "?")
	if path == "" || strings.HasPrefix(path, ":memory:") {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("create sqlite directory: %w", err)
	}
	return nil
}

func Ping(ctx context.Context, db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	return sqlDB.PingContext(ctx)
}
