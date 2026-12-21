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
