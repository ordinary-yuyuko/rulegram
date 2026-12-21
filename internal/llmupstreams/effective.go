package llmupstreams

import "time"

type RetrySettings struct {
	TimeoutMS      *int64
	MaxRetries     *int
	RetryBackoffMS *int64
}

type Effective struct {
	Timeout    time.Duration
	MaxRetries int
	Backoff    time.Duration
}

func EffectiveOf(own RetrySettings, defaults Effective) Effective {
	e := defaults
	if own.TimeoutMS != nil {
		e.Timeout = time.Duration(*own.TimeoutMS) * time.Millisecond
	}
	if own.MaxRetries != nil {
		e.MaxRetries = *own.MaxRetries
	}
	if own.RetryBackoffMS != nil {
		e.Backoff = time.Duration(*own.RetryBackoffMS) * time.Millisecond
	}
	return e
}

const WarningRetriesExceedTaskTimeout = "retries_exceed_task_timeout"

func RetryWarnings(e Effective, taskTimeout time.Duration) []string {
	if taskTimeout > 0 && e.Timeout*time.Duration(e.MaxRetries+1) > taskTimeout {
		return []string{WarningRetriesExceedTaskTimeout}
	}
	return []string{}
}

func (s *Service) retryView(own RetrySettings) (Effective, []string) {
	e := EffectiveOf(own, s.o.Defaults)
	return e, RetryWarnings(e, s.o.TaskTimeout)
}
