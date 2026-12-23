package bot

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/rulegram/internal/testutil/faketg"
)

type blockingJob struct {
	started chan struct{}
	release chan struct{}
	mu      sync.Mutex
	ctxErr  error
	ran     bool
}

func newBlockingJob() *blockingJob {
	return &blockingJob{started: make(chan struct{}), release: make(chan struct{})}
}

func (j *blockingJob) route(d *dispatcher, work context.Context) tgbot.HandlerFunc {
	return func(_ context.Context, _ *tgbot.Bot, u *models.Update) {
		d.Submit(work, 1, func(ctx context.Context) {
			close(j.started)
			select {
			case <-j.release:
			case <-ctx.Done():
			}
			j.mu.Lock()
			j.ran, j.ctxErr = true, ctx.Err()
			j.mu.Unlock()
		})
	}
}

func pollerFor(t *testing.T, tg *faketg.Server, route func(*dispatcher, context.Context) tgbot.HandlerFunc, w waitFunc) *poller {
	t.Helper()
	p, err := startPoller(context.Background(), pollerConfig{
		Token: faketg.Token, Endpoint: tg.URL(), Allowed: AllowedUpdates,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Wait: w, Route: route,
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPollerDrainsQueueWithLiveContext(t *testing.T) {
	tg := faketg.New(t)
	job := newBlockingJob()
	var waited []time.Duration
	var mu sync.Mutex
	p := pollerFor(t, tg, job.route, func(done <-chan struct{}, d time.Duration) bool {
		mu.Lock()
		waited = append(waited, d)
		mu.Unlock()
		<-done
		return true
	})
	tg.PushMessage(models.ChatTypePrivate, 42, "en", "hi")
	<-job.started
	stopped := make(chan struct{})
	go func() { p.Stop(); close(stopped) }()
	select {
	case <-stopped:
		t.Fatal("stop returned before the queue drained")
	case <-time.After(100 * time.Millisecond):
	}
	close(job.release)
	select {
	case <-stopped:
	case <-time.After(testWait):
		t.Fatal("stop did not return")
	}
	job.mu.Lock()
	defer job.mu.Unlock()
	if !job.ran || job.ctxErr != nil {
		t.Fatalf("job ran=%v ctx err=%v", job.ran, job.ctxErr)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(waited, []time.Duration{drainWait}) || drainWait != 20*time.Second {
		t.Fatalf("waited %v", waited)
	}
}

func TestPollerDrainGivesUp(t *testing.T) {
	tg := faketg.New(t)
	job := newBlockingJob()
	p := pollerFor(t, tg, job.route, func(<-chan struct{}, time.Duration) bool { return false })
	tg.PushMessage(models.ChatTypePrivate, 42, "en", "hi")
	<-job.started
	p.Stop()
	job.mu.Lock()
	defer job.mu.Unlock()
	if !job.ran || job.ctxErr == nil {
		t.Fatalf("job ran=%v ctx err=%v", job.ran, job.ctxErr)
	}
}

func TestPollerLongPollAndUpdates(t *testing.T) {
	tg := faketg.New(t)
	p := pollerFor(t, tg, (&blockingJob{}).route, realWait)
	defer p.Stop()
	calls := tg.WaitFor("getUpdates", 1, testWait)
	if len(calls) == 0 {
		t.Fatal("no getUpdates")
	}
	if pollTimeout != 25*time.Second || calls[0].Params["timeout"] != "24" {
		t.Fatalf("poll timeout %v, sent %q", pollTimeout, calls[0].Params["timeout"])
	}
	got := tg.AllowedUpdates()
	want := []string{"message", "edited_message", "callback_query", "my_chat_member", "chat_member", "chat_join_request"}
	if !slices.Equal(got, want) {
		t.Fatalf("allowed_updates %v", got)
	}
}

func TestPollerErrorsRedacted(t *testing.T) {
	tg := faketg.New(t)
	var out syncBuffer
	tok := "7123456789:AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw_"
	tg.FailNextWith("getUpdates", 0, 1, 400, "Bad Request: "+tok)
	p, err := startPoller(context.Background(), pollerConfig{
		Token: faketg.Token, Endpoint: tg.URL(), Allowed: AllowedUpdates,
		Log: slog.New(slog.NewTextHandler(&out, nil)), Wait: realWait, Route: (&blockingJob{}).route,
	})
	if err != nil {
		t.Fatal(err)
	}
	tg.WaitFor("getUpdates", 2, 10*time.Second)
	p.Stop()
	log := out.String()
	if !strings.Contains(log, "telegram polling error") || strings.Contains(log, "AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw_") {
		t.Fatalf("log:\n%s", log)
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
