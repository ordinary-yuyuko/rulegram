package testutil

import (
	"testing"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/testutil/testdb"
)

func OpenTestDB(t testing.TB) *gorm.DB { return testdb.Open(t) }
