package kv

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

func TaskKey(taskID string) string { return "mdm:task:" + taskID }

// SeenMsgKey carries the bot because in basic groups each bot numbers messages on its own: after a
// switch of service bot, the new bot's message IDs could collide with ones the old bot already saw.
func SeenMsgKey(groupID, botID, msgID, editDate int64) string {
	return fmt.Sprintf("mdm:seen:msg:%d:%d:%d:%d", groupID, botID, msgID, editDate)
}

// The two join keys deliberately leave out the bot: they name a person and a moment, and the same
// join must not be processed twice when the service bot changes at that moment.
func SeenJoinKey(groupID, memberID, date int64) string {
	return fmt.Sprintf("mdm:seen:join:%d:%d:%d", groupID, memberID, date)
}

func SeenJoinRequestKey(groupID, userID, date int64) string {
	return fmt.Sprintf("mdm:seen:jr:%d:%d:%d", groupID, userID, date)
}

func TraceKey(traceID string) string { return "mdm:trace:" + traceID }

func BlueprintTracesKey(blueprintID int64) string {
	return fmt.Sprintf("mdm:bp:traces:%d", blueprintID)
}

func BlueprintFailedTracesKey(blueprintID int64) string {
	return fmt.Sprintf("mdm:bp:tracefail:%d", blueprintID)
}

func ProfileGenKey(kind string) string { return "mdm:prof:gen:" + kind }

func ProfileKey(gen int64, kind string, botID int64, target string) string {
	if botID == 0 {
		return fmt.Sprintf("mdm:prof:%d:%s:%s", gen, kind, target)
	}
	return fmt.Sprintf("mdm:prof:%d:%s:%d:%s", gen, kind, botID, target)
}

func (s *Store) SetNX(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return s.c.SetNX(ctx, key, "", ttl).Result()
}

func (s *Store) Incr(ctx context.Context, key string) error {
	return s.c.Incr(ctx, key).Err()
}

func (s *Store) SetJSON(ctx context.Context, key string, v []byte, ttl time.Duration) error {
	return s.c.Set(ctx, key, v, ttl).Err()
}

func (s *Store) GetBytes(ctx context.Context, key string) ([]byte, bool, error) {
	b, err := s.c.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return b, true, nil
}

func QuotaFailKey(blueprintID int64) string {
	return fmt.Sprintf("mdm:bp:quota:%d", blueprintID)
}

func RetentionSweepKey() string { return "mdm:retention:sweep" }

func (s *Store) GetMany(ctx context.Context, keys []string) ([][]byte, error) {
	if len(keys) == 0 {
		return [][]byte{}, nil
	}
	vals, err := s.c.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, err
	}
	out := make([][]byte, len(vals))
	for i, v := range vals {
		if str, ok := v.(string); ok {
			out[i] = []byte(str)
		}
	}
	return out, nil
}

func GroupKVBusyMarkKey(blueprintID int64) string {
	return fmt.Sprintf("mdm:bp:kvbusy:%d", blueprintID)
}

func GroupKVBusyKey(groupID int64, at time.Time) string {
	return fmt.Sprintf("mdm:gkv:busy:%d:%d", groupID, at.Unix()/3600)
}

func (s *Store) AddGroupKVBusy(ctx context.Context, groupID int64, now time.Time) error {
	key := GroupKVBusyKey(groupID, now)
	_, err := s.c.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.Incr(ctx, key)
		p.Expire(ctx, key, 25*time.Hour)
		return nil
	})
	return err
}

func (s *Store) GroupKVBusyCounts(ctx context.Context, groupIDs []int64, now time.Time) (map[int64]int64, error) {
	out := make(map[int64]int64, len(groupIDs))
	if len(groupIDs) == 0 {
		return out, nil
	}
	keys := make([]string, 0, len(groupIDs)*24)
	for _, id := range groupIDs {
		for h := range 24 {
			keys = append(keys, GroupKVBusyKey(id, now.Add(-time.Duration(h)*time.Hour)))
		}
	}
	vals, err := s.c.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, err
	}
	for i, v := range vals {
		str, ok := v.(string)
		if !ok {
			continue
		}
		n, err := strconv.ParseInt(str, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("busy count %q: %w", str, err)
		}
		out[groupIDs[i/24]] += n
	}
	return out, nil
}
