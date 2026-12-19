package llmupstreams

import (
	"context"
	"encoding/base64"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/secrets"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/testdb"
)

type tplEnv struct {
	svc  *Service
	db   *gorm.DB
	mr   *miniredis.Miniredis
	fake *fakellm.Server
	key  secrets.Key
}

func tplSetup(t *testing.T) *tplEnv {
	t.Helper()
	db := testdb.Open(t)
	mr := miniredis.RunT(t)
	c := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = c.Close() })
	key, err := secrets.ParseKey(base64.StdEncoding.EncodeToString(make([]byte, secrets.KeySize)))
	if err != nil {
		t.Fatal(err)
	}
	fake := fakellm.New(t)
	svc := New(Options{
		DB:       db,
		KV:       kv.NewStore(c),
		Upstream: llmclient.New(llmclient.Options{Timeout: 200 * time.Millisecond}),
		Key:      key,
	})
	return &tplEnv{svc: svc, db: db, mr: mr, fake: fake, key: key}
}

func (e *tplEnv) group(t *testing.T, chatID int64) int64 {
	t.Helper()
	now := time.Now()
	g := store.Group{ChatID: chatID, Title: "g", Type: "supergroup", BotStatus: "member", JoinedAt: now, CreatedAt: now, UpdatedAt: now}
	if err := e.db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	return g.ID
}

func (e *tplEnv) llmUpstream(t *testing.T, key string) int64 {
	t.Helper()
	now := time.Now()
	c := store.LLMUpstream{Name: "c" + now.Format("150405.000000000"), Protocol: store.ProtocolOpenAI, BaseURL: e.fake.OpenAIURL(), CreatedAt: now, UpdatedAt: now}
	if err := store.CreateLLMUpstream(context.Background(), e.db, &c); err != nil {
		t.Fatal(err)
	}
	if key != "" {
		c.KeyCiphertext = e.key.Seal(secrets.LLMUpstreamOwner(c.ID), []byte(key))
		if err := store.UpdateLLMUpstream(context.Background(), e.db, &c, "key_ciphertext"); err != nil {
			t.Fatal(err)
		}
	}
	return c.ID
}
