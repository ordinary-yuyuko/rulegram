package jobs

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

var discard = slog.New(slog.DiscardHandler)

func TestRunsPeriodicallyWithoutOverlap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		var runs, active, overlap atomic.Int32
		third := make(chan struct{})
		wait := Start(ctx, discard, Job{Name: "t", Every: 5 * time.Millisecond, Run: func(context.Context) error {
			if active.Add(1) > 1 {
				overlap.Store(1)
			}
			<-time.After(10 * time.Millisecond)
			active.Add(-1)
			if runs.Add(1) == 3 {
				close(third)
			}
			return errors.New("logged, not fatal")
		}})
		<-third
		cancel()
		wait()
		if runs.Load() < 3 {
			t.Fatalf("runs = %d", runs.Load())
		}
		if overlap.Load() != 0 {
			t.Fatal("runs overlapped")
		}
	})
}

func TestFirstRunAfterOnePeriod(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var runs atomic.Int32
	wait := Start(ctx, discard, Job{Name: "t", Every: time.Hour, Run: func(context.Context) error {
		runs.Add(1)
		return nil
	}})
	cancel()
	wait()
	if runs.Load() != 0 {
		t.Fatal("ran before the first period")
	}
}
