package testvalkey

import (
	"net/url"
	"os"
	"strconv"
	"testing"
)

// URL returns the Valkey URL for a package that must not share a database with internal/app:
// go test runs packages in parallel and internal/app flushes its database for every test,
// so MADOUMAKI_TEST_VALKEY_URL keeps its server but gets the database db instead.
// It returns "miniredis" unchanged.
func URL(t testing.TB, db int) string {
	t.Helper()
	raw := os.Getenv("MADOUMAKI_TEST_VALKEY_URL")
	if raw == "miniredis" {
		return raw
	}
	if raw == "" {
		raw = "redis://127.0.0.1:6379"
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("MADOUMAKI_TEST_VALKEY_URL: %v", err)
	}
	u.Path = "/" + strconv.Itoa(db)
	return u.String()
}
