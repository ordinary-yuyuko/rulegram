package llmupstreams

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/backoff"
	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
)

const (
	LimitWhyPause       = "pause"
	LimitWhyConcurrency = "concurrency"
	LimitWhyPerMinute   = "per_minute"
)

const (
	gatePoll           = 200 * time.Millisecond
	gateSlotExtra      = 5 * time.Second
	gateReleaseTimeout = 2 * time.Second
)

type LimitSettings struct {
	MaxConcurrency *int
	PerMinute      *int
}

type gateError struct{ err error }

func (e *gateError) Error() string { return "llmupstreams: gate: " + e.err.Error() }
func (e *gateError) Unwrap() error { return e.err }

func isGateErr(err error) bool {
	var lw *LimitWaitError
	var ge *gateError
	return errors.As(err, &lw) || errors.As(err, &ge)
}

func gateToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Service) gate(id int64, lim LimitSettings, timeout time.Duration, log *slog.Logger) llmclient.Gate {
	l := kv.GateLimits{SlotTTL: timeout + gateSlotExtra}
	if lim.MaxConcurrency != nil {
		l.MaxConcurrency = *lim.MaxConcurrency
	}
	if lim.PerMinute != nil {
		l.PerMinute = *lim.PerMinute
	}
	return func(ctx context.Context) (func(), error) {
		token := gateToken()
		for {
			r, err := s.o.KV.GateAcquire(ctx, id, l, token)
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				// Valkey errors fail the call instead of letting it through, the opposite of the send-message
				// rate limit (which lets messages through): what this protects is the platform's key.
				return nil, &gateError{err}
			}
			if r.OK {
				return func() {
					rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), gateReleaseTimeout)
					defer cancel()
					if err := s.o.KV.GateRelease(rctx, r.Slot, token); err != nil {
						log.WarnContext(ctx, "release LLM upstream slot failed", "err", err)
					}
				}, nil
			}
			wait := r.Wait
			if r.Why == LimitWhyConcurrency || wait <= 0 {
				wait = gatePoll
			}
			if err := s.o.Sleep(ctx, wait); err != nil {
				if errors.Is(err, backoff.ErrTooLong) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
					return nil, &LimitWaitError{Why: r.Why, Wait: r.Wait}
				}
				return nil, err
			}
		}
	}
}

func (s *Service) pause(ctx context.Context, id int64, d time.Duration, log *slog.Logger) {
	if s.o.TaskTimeout > 0 && d > s.o.TaskTimeout {
		d = s.o.TaskTimeout
	}
	if err := s.o.KV.GatePause(context.WithoutCancel(ctx), id, d); err != nil {
		log.WarnContext(ctx, "set LLM upstream pause failed", "err", err)
	}
}
