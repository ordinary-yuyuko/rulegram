package testdb

import (
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func Open(t testing.TB) *gorm.DB {
	t.Helper()
	var cfg config.Database
	switch d := os.Getenv("RULEGRAM_TEST_DB"); d {
	case "", "sqlite":
		cfg = config.Database{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "test.db")}
	case "postgres":
		cfg = config.Database{Driver: "postgres", DSN: pgSchemaDSN(t)}
	default:
		t.Fatalf("unknown RULEGRAM_TEST_DB %q", d)
	}
	db, err := store.Open(cfg)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	// 测试按空表写断言；默认模板由 store 自己的测试覆盖
	if err := db.Where("1 = 1").Delete(&store.LLMUpstreamTemplate{}).Error; err != nil {
		t.Fatalf("clear default templates: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

// Each test gets its own schema, selected via search_path, so parallel tests and packages never share tables.
func pgSchemaDSN(t testing.TB) string {
	t.Helper()
	base := os.Getenv("RULEGRAM_TEST_PG_DSN")
	if base == "" {
		t.Fatal("RULEGRAM_TEST_PG_DSN is required when RULEGRAM_TEST_DB=postgres")
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	schema := "t_" + hex.EncodeToString(b)

	admin, err := gorm.Open(postgres.Open(base), &gorm.Config{})
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_ = admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error
		if sqlDB, err := admin.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" {
		t.Fatalf("RULEGRAM_TEST_PG_DSN must be a postgres:// URL: %v", err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}
