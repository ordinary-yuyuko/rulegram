package kv

import (
	"context"
	_ "embed"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

//go:embed scripts/turn.lua
var turnSrc string

var turnScript = redis.NewScript(turnSrc)

func TurnKey(groupID int64) string { return "mdm:gkv:turn:" + strconv.FormatInt(groupID, 10) }

type TurnStatus string

const (
	TurnOK   TurnStatus = "ok"
	TurnBusy TurnStatus = "busy"
	TurnWait TurnStatus = "wait"
	TurnLost TurnStatus = "lost"
)

type TurnResult struct {
	Status TurnStatus
	N      int64
	Wait   time.Duration
}

func (s *Store) TakeTurn(ctx context.Context, groupID int64, now time.Time, rate, burst int, maxWait time.Duration) (TurnResult, error) {
	return s.turn(ctx, groupID, now, rate, burst, "take", maxWait.Milliseconds())
}

func (s *Store) CheckTurn(ctx context.Context, groupID int64, n int64, now time.Time, rate, burst int) (TurnResult, error) {
	return s.turn(ctx, groupID, now, rate, burst, "check", n)
}

func (s *Store) turn(ctx context.Context, groupID int64, now time.Time, rate, burst int, mode string, arg int64) (TurnResult, error) {
	if rate <= 0 || burst <= 0 {
		return TurnResult{}, fmt.Errorf("turn: rate %d, burst %d", rate, burst)
	}
	raw, err := turnScript.Run(ctx, s.c, []string{TurnKey(groupID)}, now.UnixMilli(), rate, burst, mode, arg).Slice()
	if err != nil {
		return TurnResult{}, err
	}
	if len(raw) != 3 {
		return TurnResult{}, fmt.Errorf("turn.lua: unexpected reply %v", raw)
	}
	st, _ := raw[0].(string)
	n, ok1 := raw[1].(int64)
	ms, ok2 := raw[2].(int64)
	if !ok1 || !ok2 {
		return TurnResult{}, fmt.Errorf("turn.lua: unexpected reply %v", raw)
	}
	switch TurnStatus(st) {
	case TurnOK, TurnBusy, TurnWait, TurnLost:
		return TurnResult{Status: TurnStatus(st), N: n, Wait: time.Duration(ms) * time.Millisecond}, nil
	}
	return TurnResult{}, fmt.Errorf("turn.lua: unexpected reply %v", raw)
}
