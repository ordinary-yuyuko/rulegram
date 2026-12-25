package worker

import (
	"context"
	"log/slog"

	"github.com/madousho-ai/madoumaki/internal/jobs"
)

func Run(ctx context.Context, log *slog.Logger, serve func(context.Context) error, list ...jobs.Job) {
	log.InfoContext(ctx, "worker role started", "jobs", len(list))
	stopJobs := jobs.Start(ctx, log, list...)
	if serve != nil {
		if err := serve(ctx); err != nil {
			log.ErrorContext(ctx, "worker queue server failed", "err", err)
		}
	}
	stopJobs()
}
