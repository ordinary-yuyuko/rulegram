package kv

import (
	"context"
	_ "embed"
	"time"

	"github.com/redis/go-redis/v9"
)

var (
	//go:embed scripts/lease_extend.lua
	leaseExtendSrc    string
	leaseExtendScript = redis.NewScript(leaseExtendSrc)
)

func (s *Store) SetNXValue(ctx context.Context, key, value string, ttl time.Duration) (bool, error) {
	return s.c.SetNX(ctx, key, value, ttl).Result()
}

func (s *Store) ExtendIfOwner(ctx context.Context, key, value string, ttl time.Duration) (bool, error) {
	n, err := leaseExtendScript.Run(ctx, s.c, []string{key}, value, ttl.Milliseconds()).Int64()
	return n == 1, err
}

func (s *Store) ReleaseIfOwner(ctx context.Context, key, value string) (bool, error) {
	n, err := gateReleaseScript.Run(ctx, s.c, []string{key}, value).Int64()
	return n == 1, err
}
