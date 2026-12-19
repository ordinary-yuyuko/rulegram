package worker

import (
	"context"
	"log/slog"

	"github.com/ordinary-yuyuko/rulegram/internal/jobs"
)

func Run(ctx context.Context, log *slog.Logger, list ...jobs.Job) {
	log.Info("worker role started", "jobs", len(list))
	jobs.Start(ctx, log, list...)()
}
