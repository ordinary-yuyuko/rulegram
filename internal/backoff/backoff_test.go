package backoff

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDelay(t *testing.T) {
	base := 100 * time.Millisecond
	for retry, want := range map[int]time.Duration{1: base, 2: 2 * base, 3: 4 * base} {
		if got := Delay(base, retry); got != want {
			t.Errorf("Delay(%s, %d) = %s, want %s", base, retry, got, want)
		}
	}
	if got, want := Delay(30*time.Second, 5), 480*time.Second; got != want {
		t.Errorf("Delay(30s, 5) = %s, want %s", got, want)
	}
}

func TestSleepNonPositive(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, d := range []time.Duration{0, -time.Second} {
		if err := Sleep(ctx, d); err != nil {
			t.Errorf("Sleep(%s) = %v, want nil", d, err)
		}
	}
}

func TestSleepExceedsDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := Sleep(ctx, time.Hour)
	if !errors.Is(err, ErrTooLong) {
		t.Fatalf("err = %v, want ErrTooLong", err)
	}
	if el := time.Since(start); el > 10*time.Millisecond {
		t.Errorf("waited %s, want immediate return", el)
	}
}

func TestSleepNoDeadline(t *testing.T) {
	start := time.Now()
	if err := Sleep(context.Background(), 20*time.Millisecond); err != nil {
		t.Fatalf("err = %v", err)
	}
	if el := time.Since(start); el < 20*time.Millisecond {
		t.Errorf("returned after %s, want at least 20ms", el)
	}
}

func TestSleepCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(10 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	err := Sleep(ctx, time.Hour)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if el := time.Since(start); el > time.Second {
		t.Errorf("waited %s after cancel", el)
	}
}

var _ Sleeper = Sleep
