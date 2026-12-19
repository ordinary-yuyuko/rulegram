package runner

import (
	"context"
	"errors"

	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
)

const (
	CategoryUnavailable = "unavailable"
	CategoryUpstream    = "upstream"
	CategoryTimeout     = "timeout"
	CategoryInternal    = "internal"

	ReasonTaskTimeout = "task_timeout"
	ReasonInternal    = "internal"

	ReasonStagingMissing = "staging_missing"
)

var errPanic = errors.New("runner: node panicked")

func classify(taskCtx context.Context, err error) records.StepError {
	if errors.Is(taskCtx.Err(), context.DeadlineExceeded) {
		return records.StepError{Category: CategoryTimeout, Reason: ReasonTaskTimeout}
	}
	var rej *llmupstreams.Rejection
	if errors.As(err, &rej) {
		return records.StepError{Category: CategoryUnavailable, Reason: rej.Reason}
	}
	var ue *llmclient.Error
	if errors.As(err, &ue) {
		return records.StepError{Category: CategoryUpstream, Reason: ue.Kind}
	}
	return internalErr()
}

func internalErr() records.StepError {
	return records.StepError{Category: CategoryInternal, Reason: ReasonInternal}
}
