package kv

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// The failed set mirrors the failed members of the traces set so the blueprint list can count them
// without reading every trace body; counting intersects the two so caps and expiry apply to both.
func (s *Store) PutTrace(ctx context.Context, blueprintID int64, traceID string, body []byte, now time.Time, ttl time.Duration, keep int, failed bool) error {
	set := BlueprintTracesKey(blueprintID)
	cutoff := "(" + strconv.FormatInt(now.Add(-ttl).UnixMilli(), 10)
	_, err := s.c.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.Set(ctx, TraceKey(traceID), body, ttl)
		p.ZAdd(ctx, set, redis.Z{Score: float64(now.UnixMilli()), Member: traceID})
		p.ZRemRangeByScore(ctx, set, "-inf", cutoff)
		p.ZRemRangeByRank(ctx, set, 0, int64(-(keep + 1)))
		p.Expire(ctx, set, ttl)
		if failed {
			fail := BlueprintFailedTracesKey(blueprintID)
			p.ZAdd(ctx, fail, redis.Z{Score: float64(now.UnixMilli()), Member: traceID})
			p.ZRemRangeByScore(ctx, fail, "-inf", cutoff)
			p.ZRemRangeByRank(ctx, fail, 0, int64(-(keep + 1)))
			p.Expire(ctx, fail, ttl)
		}
		return nil
	})
	return err
}

func (s *Store) FailedTraceCounts(ctx context.Context, blueprintIDs []int64, now time.Time, ttl time.Duration) (map[int64]int, error) {
	out := make(map[int64]int, len(blueprintIDs))
	if len(blueprintIDs) == 0 {
		return out, nil
	}
	cutoff := "(" + strconv.FormatInt(now.Add(-ttl).UnixMilli(), 10)
	cmds := make([]*redis.IntCmd, len(blueprintIDs))
	_, err := s.c.TxPipelined(ctx, func(p redis.Pipeliner) error {
		for i, id := range blueprintIDs {
			p.ZRemRangeByScore(ctx, BlueprintFailedTracesKey(id), "-inf", cutoff)
			cmds[i] = p.ZInterCard(ctx, 0, BlueprintFailedTracesKey(id), BlueprintTracesKey(id))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i, id := range blueprintIDs {
		if n := cmds[i].Val(); n > 0 {
			out[id] = int(n)
		}
	}
	return out, nil
}

func (s *Store) RecentTraces(ctx context.Context, blueprintID int64, n int) ([][]byte, error) {
	ids, err := s.c.ZRangeArgs(ctx, redis.ZRangeArgs{Key: BlueprintTracesKey(blueprintID), Start: 0, Stop: int64(n - 1), Rev: true}).Result()
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = TraceKey(id)
	}
	vals, err := s.c.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, err
	}
	out := make([][]byte, 0, len(vals))
	for _, v := range vals {
		if str, ok := v.(string); ok {
			out = append(out, []byte(str))
		}
	}
	return out, nil
}

func (s *Store) TraceInSet(ctx context.Context, blueprintID int64, traceID string) ([]byte, bool, error) {
	if err := s.c.ZScore(ctx, BlueprintTracesKey(blueprintID), traceID).Err(); err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, false, nil
		}
		return nil, false, err
	}
	b, err := s.c.Get(ctx, TraceKey(traceID)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return b, true, nil
}

func (s *Store) DropTraces(ctx context.Context, blueprintID int64) error {
	return s.dropTraces(ctx, blueprintID, QuotaFailKey(blueprintID), GroupKVBusyMarkKey(blueprintID))
}

// ClearTraces keeps the quota and group KV busy marks: they back their own failure notices, not this log.
func (s *Store) ClearTraces(ctx context.Context, blueprintID int64) error {
	return s.dropTraces(ctx, blueprintID)
}

func (s *Store) dropTraces(ctx context.Context, blueprintID int64, extra ...string) error {
	set := BlueprintTracesKey(blueprintID)
	ids, err := s.c.ZRange(ctx, set, 0, -1).Result()
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(ids)+2+len(extra))
	for _, id := range ids {
		keys = append(keys, TraceKey(id))
	}
	keys = append(keys, set, BlueprintFailedTracesKey(blueprintID))
	keys = append(keys, extra...)
	return s.c.Del(ctx, keys...).Err()
}
