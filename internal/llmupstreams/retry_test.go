package llmupstreams

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
)

func TestRetryRule(t *testing.T) {
	live := context.Background()
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tc := range []struct {
		name string
		ctx  context.Context
		err  error
		want bool
	}{
		{"rate_limited", live, &llmclient.Error{Kind: llmclient.KindRateLimited, Status: 429}, true},
		{"upstream_error", live, &llmclient.Error{Kind: llmclient.KindUpstreamError, Status: 503}, true},
		{"timeout_network", live, &llmclient.Error{Kind: llmclient.KindTimeoutNetwork}, true},
		{"wrapped", live, fmt.Errorf("x: %w", &llmclient.Error{Kind: llmclient.KindUpstreamError}), true},
		{"invalid_key", live, &llmclient.Error{Kind: llmclient.KindInvalidKey, Status: 401}, false},
		{"bad_request", live, &llmclient.Error{Kind: llmclient.KindBadRequest, Status: 400}, false},
		{"unparseable", live, &llmclient.Error{Kind: llmclient.KindUnparseable}, false},
		{"context ended", ended, &llmclient.Error{Kind: llmclient.KindUpstreamError, Status: 503}, false},
		{"context error", live, context.Canceled, false},
		{"gate error", live, errors.New("valkey down"), false},
		{"success", live, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldRetry(tc.ctx, tc.err); got != tc.want {
				t.Fatalf("shouldRetry = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestEffectiveOf(t *testing.T) {
	def := Effective{Timeout: 30 * time.Second, MaxRetries: 2, Backoff: time.Second}
	to, mr, bo := int64(5000), 0, int64(250)
	for i := 0; i < 8; i++ {
		var own RetrySettings
		want := def
		if i&1 != 0 {
			own.TimeoutMS = &to
			want.Timeout = 5 * time.Second
		}
		if i&2 != 0 {
			own.MaxRetries = &mr
			want.MaxRetries = 0
		}
		if i&4 != 0 {
			own.RetryBackoffMS = &bo
			want.Backoff = 250 * time.Millisecond
		}
		if got := EffectiveOf(own, def); got != want {
			t.Fatalf("row %d: EffectiveOf = %+v, want %+v", i, got, want)
		}
	}
}
