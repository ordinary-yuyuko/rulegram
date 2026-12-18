package worker

import (
	"context"
	"log/slog"
)

func Run(ctx context.Context, log *slog.Logger) {
	log.Info("worker role started (no tasks in milestone 1)")
	<-ctx.Done()
}
