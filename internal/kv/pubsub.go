package kv

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const BotsChangedChannel = "mdm:bots:changed"

func BotsRecycleKey(day string) string { return "mdm:bots:recycle:" + day }

func BotRegRateKey(tgID int64) string { return "mdm:rl:botreg:" + strconv.FormatInt(tgID, 10) }

func UserBotDMKey(botID, tgID int64) string {
	return "mdm:ubot:dm:" + strconv.FormatInt(botID, 10) + ":" + strconv.FormatInt(tgID, 10)
}

func BotLastKey(botID int64) string { return "mdm:bots:last:" + strconv.FormatInt(botID, 10) }

const botLastTTL = 30 * 24 * time.Hour

func (s *Store) Publish(ctx context.Context, channel string) error {
	return s.c.Publish(ctx, channel, "").Err()
}

type Subscription struct {
	C  <-chan struct{}
	ps *redis.PubSub
}

func (s *Store) Subscribe(ctx context.Context, channel string) (*Subscription, error) {
	ps := s.c.Subscribe(ctx, channel)
	if _, err := ps.Receive(ctx); err != nil {
		_ = ps.Close()
		return nil, err
	}
	out := make(chan struct{}, 1)
	go func() {
		defer close(out)
		for range ps.Channel() {
			select {
			case out <- struct{}{}:
			default:
			}
		}
	}()
	return &Subscription{C: out, ps: ps}, nil
}

func (s *Subscription) Close() error { return s.ps.Close() }

func (s *Store) SetBotLast(ctx context.Context, botID int64, at time.Time) error {
	return s.c.Set(ctx, BotLastKey(botID), strconv.FormatInt(at.UnixMilli(), 10), botLastTTL).Err()
}

func (s *Store) BotLast(ctx context.Context, botIDs []int64) (map[int64]time.Time, error) {
	out := map[int64]time.Time{}
	if len(botIDs) == 0 {
		return out, nil
	}
	keys := make([]string, len(botIDs))
	for i, id := range botIDs {
		keys[i] = BotLastKey(id)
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
		ms, err := strconv.ParseInt(str, 10, 64)
		if err != nil {
			continue
		}
		out[botIDs[i]] = time.UnixMilli(ms).UTC()
	}
	return out, nil
}

func UserBotRetryKey(botID int64) string { return "mdm:ubot:retry:" + strconv.FormatInt(botID, 10) }

const BotLeaderKey = "mdm:bots:leader"

func (s *Store) GetString(ctx context.Context, key string) (string, bool, error) {
	v, err := s.c.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}
