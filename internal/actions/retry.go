package actions

import (
	"context"
	"errors"
	"time"

	"github.com/madousho-ai/madoumaki/internal/backoff"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

const (
	maxRateRetries = 2
	rateRetryFloor = time.Second
)

const (
	StopRetriesExhausted    = "retries_exhausted"
	StopWaitExceedsDeadline = "wait_exceeds_deadline"
)

const OutcomeOK = "ok"

type Attempt struct {
	StartedAt  time.Time
	Duration   time.Duration
	Outcome    string
	RetryAfter time.Duration
	Stop       string
}

// Only the timeout and the Telegram call are retried. allowSend and reserveDM stay outside on
// purpose: wrapping the whole of do or dmOne would take another send-limit or merge slot on
// every retry. A 429 means Telegram did nothing, so calling again has no side effect. Only
// telegram.RetryAfter is used here; actions must not import go-telegram/bot.
func (s *Service) callRetrying(ctx context.Context, ch choice, req Request, out *Composed) (int, []Attempt, error) {
	var attempts []Attempt
	for n := 1; ; n++ {
		// Checked on every round: a 429 can wait a long time, the group's service bot may change
		// meanwhile, and the action must then be dropped rather than sent through another bot.
		tg, _, rerr := s.o.Bots.Resolve(ctx, req.Group.ID, Ref{BotID: req.BotID, Epoch: req.Epoch})
		if rerr != nil {
			return 0, attempts, errNotCurrent
		}
		at, start := s.o.Clock(), time.Now()
		cctx, cancel := context.WithTimeout(ctx, s.o.CallTimeout)
		sent, err := s.call(cctx, tg, ch.Call, req, out)
		cancel()
		a := Attempt{StartedAt: at, Duration: time.Since(start), Outcome: OutcomeOK}
		if err != nil {
			if c := classify(ch, err); c.Result != ResultOK {
				a.Outcome = c.Reason
			}
		}
		wait, limited := telegram.RetryAfter(err)
		a.RetryAfter = wait
		if !limited {
			return sent, append(attempts, a), err
		}
		if n > maxRateRetries {
			a.Stop = StopRetriesExhausted
			return sent, append(attempts, a), err
		}
		if wait <= 0 {
			wait = rateRetryFloor
		}
		if serr := s.o.Sleep(ctx, wait); serr != nil {
			if errors.Is(serr, backoff.ErrTooLong) {
				a.Stop = StopWaitExceedsDeadline
			}
			return sent, append(attempts, a), err
		}
		attempts = append(attempts, a)
	}
}
