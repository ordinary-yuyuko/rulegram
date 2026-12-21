package llmupstreams

import (
	"reflect"
	"testing"
	"time"
)

func TestRetryWarnings(t *testing.T) {
	task := 120 * time.Second
	for _, tc := range []struct {
		name string
		e    Effective
		want []string
	}{
		{"30s x 3", Effective{Timeout: 30 * time.Second, MaxRetries: 2}, nil},
		{"40s x 3 equals task", Effective{Timeout: 40 * time.Second, MaxRetries: 2}, nil},
		{"60s x 3", Effective{Timeout: 60 * time.Second, MaxRetries: 2}, []string{WarningRetriesExceedTaskTimeout}},
		{"no task timeout", Effective{Timeout: 60 * time.Second, MaxRetries: 5}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tt := task
			if tc.name == "no task timeout" {
				tt = 0
			}
			got := RetryWarnings(tc.e, tt)
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("RetryWarnings = %v, want %v", got, tc.want)
			}
		})
	}
}
