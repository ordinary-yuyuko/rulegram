package config

import (
	"errors"
	"io/fs"
	"os"
	"time"

	// Looks unused, but without it startup fails on images that ship no zoneinfo files.
	_ "time/tzdata"

	"github.com/BurntSushi/toml"
)

const DefaultSQLiteDSN = "/data/madoumaki.db"

type Config struct {
	App      App      `toml:"app"`
	Telegram Telegram `toml:"telegram"`
	Auth     Auth     `toml:"auth"`
	Database Database `toml:"database"`
	Valkey   Valkey   `toml:"valkey"`
	Net      Net      `toml:"net"`
	Log      Log      `toml:"log"`
	Groups   Groups   `toml:"groups"`
	Secrets  Secrets  `toml:"secrets"`
	LLM      LLM      `toml:"llm"`
	Worker   Worker   `toml:"worker"`
	Images   Images   `toml:"images"`
	Queue    Queue    `toml:"queue"`
	Quota    Quota    `toml:"quota"`
	Exports  Exports  `toml:"exports"`

	envErrs []error
}

type Secrets struct {
	Key string `toml:"key"`
}

type Images struct {
	Dir string `toml:"dir"`
}

type Exports struct {
	Backend  string                   `toml:"backend"`
	TempDir  string                   `toml:"temp_dir"`
	Backends map[string]ExportBackend `toml:"backends"`
}

type ExportBackend struct {
	Type            string `toml:"type"`
	Dir             string `toml:"dir"`
	Endpoint        string `toml:"endpoint"`
	PublicEndpoint  string `toml:"public_endpoint"`
	Region          string `toml:"region"`
	Bucket          string `toml:"bucket"`
	Prefix          string `toml:"prefix"`
	PathStyle       bool   `toml:"path_style"`
	AccessKeyID     string `toml:"access_key_id"`
	SecretAccessKey string `toml:"secret_access_key"`
}

type Worker struct {
	Concurrency int `toml:"concurrency"`
}

type LLM struct {
	Timeout      time.Duration `toml:"timeout"`
	MaxRetries   int           `toml:"max_retries"`
	RetryBackoff time.Duration `toml:"retry_backoff"`
}

type Queue struct {
	MaxWait time.Duration `toml:"max_wait"`
}

type Quota struct {
	Timezone string `toml:"timezone"`

	loc *time.Location
}

func (q Quota) Location() *time.Location {
	return q.loc
}

type App struct {
	PublicURL string   `toml:"public_url"`
	Listen    string   `toml:"listen"`
	Roles     []string `toml:"roles"`
}

type Telegram struct {
	Token       string `toml:"token"`
	APIEndpoint string `toml:"api_endpoint"`
	BotFatherID int64  `toml:"botfather_id"`
}

type Auth struct {
	RootIDs []int64 `toml:"root_ids"`
}

type Database struct {
	Driver string `toml:"driver"`
	DSN    string `toml:"dsn"`
}

type Valkey struct {
	URL string `toml:"url"`
}

type Net struct {
	TrustedProxies []string `toml:"trusted_proxies"`
}

type Log struct {
	Level string `toml:"level"`
}

type Groups struct {
	LeaveNotice           bool          `toml:"leave_notice"`
	AdminRefresh          time.Duration `toml:"admin_refresh"`
	AdminSweepInterval    time.Duration `toml:"admin_sweep_interval"`
	AdminSweepConcurrency int           `toml:"admin_sweep_concurrency"`
	DefaultLocale         string        `toml:"default_locale"`
	RetentionAfterLeft    time.Duration `toml:"retention_after_left"`
}

func Default() *Config {
	return &Config{
		App:      App{Listen: ":8080", Roles: []string{"http", "bot", "worker"}},
		Telegram: Telegram{APIEndpoint: "https://api.telegram.org", BotFatherID: 93372553},
		Database: Database{Driver: "sqlite"},
		Log:      Log{Level: "info"},
		Groups: Groups{
			LeaveNotice:           true,
			AdminRefresh:          5 * time.Minute,
			AdminSweepInterval:    time.Minute,
			AdminSweepConcurrency: 2,
			DefaultLocale:         "en",
		},
		LLM:     LLM{Timeout: 30 * time.Second, MaxRetries: 2, RetryBackoff: time.Second},
		Worker:  Worker{Concurrency: 10},
		Queue:   Queue{MaxWait: 10 * time.Minute},
		Quota:   Quota{Timezone: "UTC"},
		Exports: Exports{TempDir: "data/exports-tmp"},
	}
}

// Env parse failures are deferred to Validate so that all problems are reported together at startup.
func Load(path string) (*Config, error) {
	cfg := Default()
	if path != "" {
		if _, err := toml.DecodeFile(path, cfg); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	fileSecretsKey := cfg.Secrets.Key
	cfg.applyEnv(os.LookupEnv)
	// Unlike every other key, secrets.key from the file beats the env: the key can never be rotated,
	// so a stray MADOUMAKI_SECRETS_KEY must not silently replace the one pinned in the config.
	if fileSecretsKey != "" {
		cfg.Secrets.Key = fileSecretsKey
	}
	// The SQLite default DSN is applied last so that driver=postgres without a dsn is still caught by Validate.
	if cfg.Database.Driver == "sqlite" && cfg.Database.DSN == "" {
		cfg.Database.DSN = DefaultSQLiteDSN
	}
	return cfg, nil
}
