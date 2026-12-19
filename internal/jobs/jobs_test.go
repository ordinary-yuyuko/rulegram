package jobs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestRunsPeriodicallyWithoutOverlap(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var runs, active, overlap atomic.Int32
	wait := Start(ctx, discard, Job{Name: "t", Every: 5 * time.Millisecond, Run: func(context.Context) error {
		if active.Add(1) > 1 {
			overlap.Store(1)
		}
		time.Sleep(10 * time.Millisecond)
		active.Add(-1)
		runs.Add(1)
		return errors.New("logged, not fatal")
	}})
	deadline := time.Now().Add(5 * time.Second)
	for runs.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	wait()
	if runs.Load() < 3 {
		t.Fatalf("runs = %d", runs.Load())
	}
	if overlap.Load() != 0 {
		t.Fatal("runs overlapped")
	}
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
