package kv

import (
	"context"
	_ "embed"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

var (
	//go:embed scripts/gate_acquire.lua
	gateAcquireSrc string
	//go:embed scripts/gate_release.lua
	gateReleaseSrc string
	//go:embed scripts/gate_pause.lua
	gatePauseSrc string

	gateAcquireScript = redis.NewScript(gateAcquireSrc)
	gateReleaseScript = redis.NewScript(gateReleaseSrc)
	gatePauseScript   = redis.NewScript(gatePauseSrc)
)

func LLMPauseKey(id int64) string { return "rg:llm:pause:" + strconv.FormatInt(id, 10) }

func LLMSlotKey(id int64, n int) string {
	return "rg:llm:slot:" + strconv.FormatInt(id, 10) + ":" + strconv.Itoa(n)
}

func LLMRateKey(id int64) string { return "rg:llm:rpm:" + strconv.FormatInt(id, 10) }

type GateLimits struct {
	MaxConcurrency int
	PerMinute      int
	SlotTTL        time.Duration
}

type GateResult struct {
	OK   bool
	Why  string
	Wait time.Duration
	Slot string
}

func (s *Store) GateAcquire(ctx context.Context, id int64, l GateLimits, token string) (GateResult, error) {
	keys := make([]string, 0, 2+l.MaxConcurrency)
	keys = append(keys, LLMPauseKey(id), LLMRateKey(id))
	for n := 1; n <= l.MaxConcurrency; n++ {
		keys = append(keys, LLMSlotKey(id, n))
	}
	ttl := l.SlotTTL.Milliseconds()
	if ttl <= 0 {
		ttl = 1
	}
	raw, err := gateAcquireScript.Run(ctx, s.c, keys, l.PerMinute, ttl, token).Slice()
	if err != nil {
		return GateResult{}, err
	}
	if len(raw) != 2 {
		return GateResult{}, fmt.Errorf("gate_acquire.lua: unexpected reply %v", raw)
	}
	why, _ := raw[0].(string)
	switch why {
	case "ok":
		slot, _ := raw[1].(string)
		return GateResult{OK: true, Slot: slot}, nil
	case "pause", "per_minute", "concurrency":
		ms, _ := raw[1].(int64)
		return GateResult{Why: why, Wait: time.Duration(ms) * time.Millisecond}, nil
	}
	return GateResult{}, fmt.Errorf("gate_acquire.lua: unexpected reply %v", raw)
}

func (s *Store) GateRelease(ctx context.Context, slot, token string) error {
	if slot == "" {
		return nil
	}
	return gateReleaseScript.Run(ctx, s.c, []string{slot}, token).Err()
}

func (s *Store) GatePause(ctx context.Context, id int64, d time.Duration) error {
	ms := d.Milliseconds()
	if ms <= 0 {
		return nil
	}
	return gatePauseScript.Run(ctx, s.c, []string{LLMPauseKey(id)}, ms).Err()
}
