package bot

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	tgbot "github.com/go-telegram/bot"

	"github.com/madousho-ai/madoumaki/internal/telegram"
)

const (
	pollTimeout = 25 * time.Second
	drainWait   = 20 * time.Second
)

type waitFunc func(done <-chan struct{}, d time.Duration) bool

func realWait(done <-chan struct{}, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

type pollerConfig struct {
	Token    string
	Endpoint string
	Client   *http.Client
	Allowed  []string
	Log      *slog.Logger
	Wait     waitFunc
	Route    func(d *dispatcher, work context.Context) tgbot.HandlerFunc
	OnStart  func(ctx context.Context, b *tgbot.Bot) error
	OnError  func(err error, cancel context.CancelFunc)
	Watch    func(ctx context.Context, cancel context.CancelFunc)
}

type poller struct {
	cancel     context.CancelFunc
	workCancel context.CancelFunc
	done       chan struct{}
	d          *dispatcher
	wait       waitFunc
}

func startPoller(parent context.Context, cfg pollerConfig) (*poller, error) {
	client := cfg.Client
	if client == nil {
		client = &http.Client{}
	}
	if cfg.Wait == nil {
		cfg.Wait = realWait
	}
	// The dispatcher's jobs get this context, not the polling one: updates in the queue were already
	// confirmed to Telegram by the next getUpdates, so if they are not handled they are lost.
	work, workCancel := context.WithCancel(context.WithoutCancel(parent))
	d := newDispatcher()
	log := cfg.Log
	ctx, cancel := context.WithCancel(parent)
	b, err := tgbot.New(cfg.Token,
		tgbot.WithServerURL(cfg.Endpoint),
		tgbot.WithSkipGetMe(),
		tgbot.WithAllowedUpdates(cfg.Allowed),
		// The library hands updates over one at a time in arrival order only with synchronous
		// handlers; the handler then fans them out per chat through the dispatcher.
		tgbot.WithNotAsyncHandlers(),
		tgbot.WithDefaultHandler(cfg.Route(d, work)),
		// The library puts the raw text of an update it cannot decode into the error, and a
		// forwarded BotFather message carries a token.
		tgbot.WithErrorsHandler(func(err error) {
			log.WarnContext(parent, "telegram polling error", "err", telegram.Redact(err.Error()))
			if cfg.OnError != nil {
				cfg.OnError(err, cancel)
			}
		}),
		tgbot.WithHTTPClient(pollTimeout, client),
	)
	if err != nil {
		cancel()
		workCancel()
		return nil, fmt.Errorf("telegram bot for %s: %w", cfg.Endpoint, err)
	}
	if cfg.OnStart != nil {
		if err := cfg.OnStart(ctx, b); err != nil {
			cancel()
			workCancel()
			return nil, err
		}
	}
	p := &poller{cancel: cancel, workCancel: workCancel, done: make(chan struct{}), d: d, wait: cfg.Wait}
	go func() {
		defer close(p.done)
		b.Start(ctx)
	}()
	if cfg.Watch != nil {
		go cfg.Watch(ctx, cancel)
	}
	return p, nil
}

func (p *poller) Done() <-chan struct{} { return p.done }

func (p *poller) Stop() {
	p.cancel()
	<-p.done
	drained := make(chan struct{})
	go func() {
		p.d.Wait()
		close(drained)
	}()
	if !p.wait(drained, drainWait) {
		p.workCancel()
		<-drained
	}
	p.workCancel()
}
