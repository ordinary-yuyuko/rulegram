package worker

import (
	"context"
	"log/slog"

	"github.com/ordinary-yuyuko/rulegram/internal/jobs"
)

func Run(ctx context.Context, log *slog.Logger, serve func(context.Context) error, list ...jobs.Job) {
	log.Info("worker role started", "jobs", len(list))
	stopJobs := jobs.Start(ctx, log, list...)
	if serve != nil {
		if err := serve(ctx); err != nil {
			log.Error("worker queue server failed", "err", err)
		}
	}
	stopJobs()
}
