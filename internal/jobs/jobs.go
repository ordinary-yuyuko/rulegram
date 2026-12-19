package jobs

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

type Job struct {
	Name  string
	Every time.Duration
	Run   func(context.Context) error
}

// Start runs each job once per period, the first time one period after start so it does not
// compete with startup for Telegram. A run that overruns simply skips the periods it missed.
func Start(ctx context.Context, log *slog.Logger, jobs ...Job) (wait func()) {
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t := time.NewTimer(j.Every)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
				if err := j.Run(ctx); err != nil && ctx.Err() == nil {
					log.Warn("job failed", "job", j.Name, "err", err)
				}
				t.Reset(j.Every)
			}
		}()
	}
	return wg.Wait
}
