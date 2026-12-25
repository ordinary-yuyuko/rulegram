package kv

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

func GroupBackoffKey(chatID int64) string { return "mdm:grp:backoff:" + strconv.FormatInt(chatID, 10) }
func GroupProbeKey(chatID int64) string   { return "mdm:grp:probe:" + strconv.FormatInt(chatID, 10) }
func GroupManualKey(groupID int64) string { return "mdm:grp:manual:" + strconv.FormatInt(groupID, 10) }
func GroupNoticeKey(chatID int64) string  { return "mdm:grp:notice:" + strconv.FormatInt(chatID, 10) }

func LLMUpstreamTestKey(kind byte, id int64) string {
	return "mdm:llm:test:" + string(kind) + ":" + strconv.FormatInt(id, 10)
}

func ToolModeKey(kind byte, id, rev int64, modelID string) string {
	return "mdm:llm:toolmode:" + string(kind) + ":" + strconv.FormatInt(id, 10) + ":" + strconv.FormatInt(rev, 10) + ":" + modelID
}

// TakeCooldown claims key for d. When it is already held, wait is the time left on it.
func (s *Store) TakeCooldown(ctx context.Context, key string, d time.Duration) (ok bool, wait time.Duration, err error) {
	err = s.c.SetArgs(ctx, key, "1", redis.SetArgs{Mode: "NX", TTL: d}).Err()
	if err == nil {
		return true, 0, nil
	}
	if !errors.Is(err, redis.Nil) {
		return false, 0, err
	}
	wait, err = s.Remaining(ctx, key)
	return false, wait, err
}

func (s *Store) SetBackoff(ctx context.Context, key string, d time.Duration) error {
	return s.c.Set(ctx, key, "1", d).Err()
}

func (s *Store) Remaining(ctx context.Context, key string) (time.Duration, error) {
	d, err := s.c.PTTL(ctx, key).Result()
	if err != nil {
		return 0, err
	}
	if d < 0 {
		return 0, nil
	}
	return d, nil
}

// Take deletes key and reports whether it was set, so only one caller can consume it.
func (s *Store) Take(ctx context.Context, key string) (bool, error) {
	n, err := s.c.Del(ctx, key).Result()
	return n > 0, err
}

func (s *Store) Exists(ctx context.Context, key string) (bool, error) {
	n, err := s.c.Exists(ctx, key).Result()
	return n > 0, err
}

func (s *Store) SetTTL(ctx context.Context, key string, d time.Duration) error {
	return s.c.Set(ctx, key, "1", d).Err()
}

func (s *Store) Del(ctx context.Context, key string) error {
	return s.c.Del(ctx, key).Err()
}
