package runner

import (
	"context"
	"errors"

	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
)

const (
	CategoryUnavailable = "unavailable"
	CategoryUpstream    = "upstream"
	CategoryTimeout     = "timeout"
	CategoryInternal    = "internal"
	CategoryNilInput    = "nil_input"
	CategoryExpression  = "expression"
	CategoryAction      = "action"
	CategoryQuota       = "quota"

	ReasonTaskTimeout = "task_timeout"
	ReasonInternal    = "internal"
	ReasonRecordWrite = "record_write"
	ReasonLimitWait   = "limit_wait"

	ReasonQuotaExhausted = "quota_exhausted"

	ReasonStagingMissing = "staging_missing"
)

var errPanic = errors.New("runner: node panicked")

type nilInputError struct {
	port string
}

func (e *nilInputError) Error() string { return "runner: data input " + e.port + " is nil" }

func classify(taskCtx context.Context, err error) records.StepError {
	// Must come before the task timeout check: waiting for a concurrency slot returns only when the task is
	// about to time out, so by here the task context has usually expired and would be read as task_timeout.
	var qe *llmupstreams.QuotaError
	if errors.As(err, &qe) {
		return records.StepError{Category: CategoryQuota, Reason: ReasonQuotaExhausted}
	}
	var lw *llmupstreams.LimitWaitError
	if errors.As(err, &lw) {
		return records.StepError{Category: CategoryTimeout, Reason: ReasonLimitWait}
	}
	if errors.Is(taskCtx.Err(), context.DeadlineExceeded) {
		return records.StepError{Category: CategoryTimeout, Reason: ReasonTaskTimeout}
	}
	var ni *nilInputError
	if errors.As(err, &ni) {
		return records.StepError{Category: CategoryNilInput, Reason: ni.port}
	}
	var ee *nodes.ExprError
	if errors.As(err, &ee) {
		return records.StepError{Category: CategoryExpression, Reason: ee.Issue.Code}
	}
	var ae *nodes.ActionError
	if errors.As(err, &ae) {
		return records.StepError{Category: CategoryAction, Reason: ae.Reason}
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
