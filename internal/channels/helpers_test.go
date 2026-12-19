package channels

import (
	"crypto/rand"
	"encoding/base64"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/secrets"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakeupstream"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/testdb"
	"github.com/ordinary-yuyuko/rulegram/internal/upstream"
)

type testEnv struct {
	svc  *Service
	db   *gorm.DB
	mr   *miniredis.Miniredis
	kv   *kv.Store
	fake *fakeupstream.Server
	key  secrets.Key
}

func randomKey(t *testing.T) secrets.Key {
	t.Helper()
	b := make([]byte, secrets.KeySize)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	k, err := secrets.ParseKey(base64.StdEncoding.EncodeToString(b))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func newTestService(t *testing.T, opts ...func(*Options)) *testEnv {
	t.Helper()
	db := testdb.Open(t)
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	e := &testEnv{db: db, mr: mr, kv: kv.NewStore(rc), fake: fakeupstream.New(t), key: randomKey(t)}
	o := Options{
		DB:       db,
		KV:       e.kv,
		Upstream: upstream.New(upstream.Options{Timeout: 2 * time.Second}),
		Key:      e.key,
	}
	for _, f := range opts {
		f(&o)
	}
	e.svc = New(o)
	return e
}
