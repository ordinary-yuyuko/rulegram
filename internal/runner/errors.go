package runner

import (
	"context"
	"errors"

	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/records"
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
	CategoryGroupKV     = "group_kv"

	CategoryServiceBotChanged = "service_bot_changed"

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
	// Must come before the task timeout check: waiting for a concurrency slot, or for a turn at the group KV
	// store, returns only when the task is about to time out, so by here the task context has usually expired
	// and would be read as task_timeout.
	if _, ok := errors.AsType[*llmupstreams.QuotaError](err); ok {
		return records.StepError{Category: CategoryQuota, Reason: ReasonQuotaExhausted}
	}
	if _, ok := errors.AsType[*llmupstreams.LimitWaitError](err); ok {
		return records.StepError{Category: CategoryTimeout, Reason: ReasonLimitWait}
	}
	var ge *groupkv.Error
	if errors.As(err, &ge) && (ge.Reason != groupkv.ReasonStorage || !errors.Is(taskCtx.Err(), context.DeadlineExceeded)) {
		return records.StepError{Category: CategoryGroupKV, Reason: ge.Reason}
	}
	if errors.Is(taskCtx.Err(), context.DeadlineExceeded) {
		return records.StepError{Category: CategoryTimeout, Reason: ReasonTaskTimeout}
	}
	if ni, ok := errors.AsType[*nilInputError](err); ok {
		return records.StepError{Category: CategoryNilInput, Reason: ni.port}
	}
	if ee, ok := errors.AsType[*nodes.ExprError](err); ok {
		return records.StepError{Category: CategoryExpression, Reason: ee.Issue.Code}
	}
	var ae *nodes.ActionError
	if errors.As(err, &ae) && ae.Reason == CategoryServiceBotChanged {
		return records.StepError{Category: CategoryServiceBotChanged, Reason: ae.Reason}
	}
	if errors.As(err, &ae) {
		return records.StepError{Category: CategoryAction, Reason: ae.Reason}
	}
	if rej, ok := errors.AsType[*llmupstreams.RejectionError](err); ok {
		return records.StepError{Category: CategoryUnavailable, Reason: rej.Reason}
	}
	if ue, ok := errors.AsType[*llmclient.Error](err); ok {
		return records.StepError{Category: CategoryUpstream, Reason: ue.Kind}
	}
	return internalErr()
}

func internalErr() records.StepError {
	return records.StepError{Category: CategoryInternal, Reason: ReasonInternal}
}
