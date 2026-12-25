package kv

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

func (s *Store) PutTrace(ctx context.Context, blueprintID int64, traceID string, body []byte, now time.Time, ttl time.Duration, keep int) error {
	set := BlueprintTracesKey(blueprintID)
	_, err := s.c.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.Set(ctx, TraceKey(traceID), body, ttl)
		p.ZAdd(ctx, set, redis.Z{Score: float64(now.UnixMilli()), Member: traceID})
		p.ZRemRangeByScore(ctx, set, "-inf", "("+strconv.FormatInt(now.Add(-ttl).UnixMilli(), 10))
		p.ZRemRangeByRank(ctx, set, 0, int64(-(keep + 1)))
		p.Expire(ctx, set, ttl)
		return nil
	})
	return err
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
	set := BlueprintTracesKey(blueprintID)
	ids, err := s.c.ZRange(ctx, set, 0, -1).Result()
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(ids)+3)
	for _, id := range ids {
		keys = append(keys, TraceKey(id))
	}
	keys = append(keys, set, QuotaFailKey(blueprintID), GroupKVBusyMarkKey(blueprintID))
	return s.c.Del(ctx, keys...).Err()
}
