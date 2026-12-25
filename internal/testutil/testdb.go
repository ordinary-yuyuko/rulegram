package testutil

import (
	"testing"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
)

func OpenTestDB(t testing.TB) *gorm.DB { return testdb.Open(t) }
