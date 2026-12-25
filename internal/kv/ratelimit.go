package kv

import (
	"context"
	_ "embed"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

//go:embed scripts/ratelimit.lua
var rateLimitSrc string

var rateLimitScript = redis.NewScript(rateLimitSrc)

func LoginRateKey(bucket string) string { return "mdm:rl:login:" + bucket }

func SendRateKey(groupID int64) string { return "mdm:rl:send:" + strconv.FormatInt(groupID, 10) }

func DryRateKey(groupID int64) string { return "mdm:rl:dry:" + strconv.FormatInt(groupID, 10) }

func (s *Store) Allow(ctx context.Context, bucket string, limit int, window time.Duration) (bool, time.Duration, error) {
	return s.AllowKey(ctx, LoginRateKey(bucket), limit, window)
}

func (s *Store) AllowKey(ctx context.Context, key string, limit int, window time.Duration) (bool, time.Duration, error) {
	raw, err := rateLimitScript.Run(ctx, s.c, []string{key}, window.Milliseconds()).Int64Slice()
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

func GroupKVWriteRateKey(groupID int64) string {
	return "mdm:rl:gkv:w:" + strconv.FormatInt(groupID, 10)
}

func GroupKVReadRateKey(groupID int64) string {
	return "mdm:rl:gkv:r:" + strconv.FormatInt(groupID, 10)
}
