package kv

import (
	"context"
	_ "embed"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

//go:embed scripts/ratelimit.lua
var rateLimitSrc string

var rateLimitScript = redis.NewScript(rateLimitSrc)

func LoginRateKey(bucket string) string { return "rg:rl:login:" + bucket }

func (s *Store) Allow(ctx context.Context, bucket string, limit int, window time.Duration) (bool, time.Duration, error) {
	raw, err := rateLimitScript.Run(ctx, s.c, []string{LoginRateKey(bucket)}, window.Milliseconds()).Int64Slice()
	if err != nil {
		return false, 0, err
	}
	if len(raw) != 2 {
		return false, 0, fmt.Errorf("ratelimit.lua: unexpected reply %v", raw)
	}
	if raw[0] <= int64(limit) {
		return true, 0, nil
	}
	return false, time.Duration(raw[1]) * time.Millisecond, nil
}
