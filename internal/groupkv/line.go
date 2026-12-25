package groupkv

import (
	"context"
	"errors"
	"time"

	"github.com/madousho-ai/madoumaki/internal/kv"
)

const recheckEvery = 500 * time.Millisecond

type Ticket struct {
	Free     bool
	GroupID  int64
	N        int64
	Wait     time.Duration
	deadline time.Time
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) Take(ctx context.Context, groupID int64, maxWait time.Duration) (Ticket, error) {
	e, err := s.Cached(ctx, groupID)
	if err != nil {
		return Ticket{}, fail(ReasonStorage)
	}
	if e.Disabled {
		return Ticket{}, fail(ReasonDisabled)
	}
	if e.Rate == Unlimited {
		return Ticket{Free: true, GroupID: groupID}, nil
	}
	if dl, ok := ctx.Deadline(); ok {
		maxWait = min(maxWait, time.Until(dl))
	}
	maxWait = max(maxWait, 0)
	now := s.o.Clock()
	res, err := s.o.KV.TakeTurn(ctx, groupID, now, e.Rate, e.Burst, maxWait)
	if err != nil {
		return Ticket{}, fail(ReasonStorage)
	}
	if res.Status != kv.TurnOK {
		return Ticket{}, fail(ReasonBusy)
	}
	return Ticket{GroupID: groupID, N: res.N, Wait: res.Wait, deadline: now.Add(maxWait)}, nil
}

func (s *Service) Await(ctx context.Context, t Ticket) error {
	if t.Free {
		return nil
	}
	wait := t.Wait
	for {
		left := t.deadline.Sub(s.o.Clock())
		if left <= 0 {
			return fail(ReasonBusy)
		}
		if err := s.o.Sleep(ctx, min(wait, recheckEvery, left)); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return fail(ReasonBusy)
			}
			return err
		}
		e, err := s.Cached(ctx, t.GroupID)
		if err != nil {
			return fail(ReasonStorage)
		}
		if e.Disabled {
			return fail(ReasonDisabled)
		}
		if e.Rate == Unlimited {
			return nil
		}
		res, err := s.o.KV.CheckTurn(ctx, t.GroupID, t.N, s.o.Clock(), e.Rate, e.Burst)
		if err != nil {
			return fail(ReasonStorage)
		}
		switch res.Status {
		case kv.TurnOK:
			return nil
		case kv.TurnLost:
			return fail(ReasonBusy)
		case kv.TurnBusy, kv.TurnWait:
		}
		wait = res.Wait
	}
}
