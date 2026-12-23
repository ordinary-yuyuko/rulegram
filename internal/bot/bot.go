package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/rulegram/internal/auth"
	"github.com/madousho-ai/rulegram/internal/botmsg"
	"github.com/madousho-ai/rulegram/internal/groups"
	"github.com/madousho-ai/rulegram/internal/intake"
	"github.com/madousho-ai/rulegram/internal/logx"
	taskqueue "github.com/madousho-ai/rulegram/internal/queue"
	"github.com/madousho-ai/rulegram/internal/telegram"
)

const (
	pollTimeout    = time.Minute
	callbackPrefix = "lg:"
)

type Config struct {
	Token      string
	BotID      int64
	Endpoint   string
	PublicURL  string
	HTTPClient *http.Client
	Log        *slog.Logger
}

// AllowedUpdates is sent with every getUpdates. Telegram only delivers chat_member when it is
// asked for explicitly, and an explicit list replaces the default one, so chat_join_request must be
// listed too even though the default includes it; dropping an entry silently stops admin-list updates
// (chat_member), edited messages (edited_message) or join requests (chat_join_request) reaching blueprints.
var AllowedUpdates = []string{"message", "edited_message", "callback_query", "my_chat_member", "chat_member", "chat_join_request"}

type Deps struct {
	Auth   *auth.Service
	TG     *telegram.Client
	Groups *groups.Service
	Intake intake.Accepter
	Queue  taskqueue.Queue
}

type handler struct {
	botID     int64
	svc       *auth.Service
	tg        *telegram.Client
	groups    *groups.Service
	intake    intake.Accepter
	publicURL string
	log       *slog.Logger
	queues    *dispatcher
	queue     taskqueue.Queue
}

func Start(ctx context.Context, deps Deps, cfg Config) error {
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	h := &handler{botID: cfg.BotID, svc: deps.Auth, tg: deps.TG, groups: deps.Groups, intake: deps.Intake, publicURL: cfg.PublicURL, log: log, queues: newDispatcher(), queue: deps.Queue}
	opts := []tgbot.Option{
		tgbot.WithServerURL(cfg.Endpoint),
		tgbot.WithSkipGetMe(),
		tgbot.WithAllowedUpdates(AllowedUpdates),
		// The library hands updates over one at a time in arrival order only with synchronous
		// handlers; handle then fans them out per chat through the dispatcher.
		tgbot.WithNotAsyncHandlers(),
		tgbot.WithDefaultHandler(h.handle),
		tgbot.WithErrorsHandler(func(err error) { log.Warn("telegram polling error", "err", err) }),
	}
	if cfg.HTTPClient != nil {
		opts = append(opts, tgbot.WithHTTPClient(pollTimeout, cfg.HTTPClient))
	}
	b, err := tgbot.New(cfg.Token, opts...)
	if err != nil {
		return fmt.Errorf("telegram bot for %s: %w", cfg.Endpoint, err)
	}
	// Webhook 和 getUpdates 互斥：只要还残留一个 Webhook（例如以前部署设置过），
	// 长轮询就收不到任何更新。drop_pending_updates 保持 false，不丢掉停机期间的消息。
	if _, err := b.DeleteWebhook(ctx, &tgbot.DeleteWebhookParams{DropPendingUpdates: false}); err != nil {
		return fmt.Errorf("telegram deleteWebhook at %s: %w", cfg.Endpoint, err)
	}
	h.registerCommands(ctx, b)
	b.Start(ctx)
	h.queues.Wait()
	return nil
}

// 命令菜单只是提示，注册失败不影响命令本身，所以只告警、不阻止启动。
// 默认列表用英文，zh 客户端另给一份；Telegram 按客户端语言的前两位匹配 language_code。
func (h *handler) registerCommands(ctx context.Context, b *tgbot.Bot) {
	for _, lang := range []string{"", "zh"} {
		_, err := b.SetMyCommands(ctx, &tgbot.SetMyCommandsParams{
			Commands: []models.BotCommand{
				{Command: "start", Description: botmsg.Text(lang, botmsg.KindStartCommand, nil)},
				{Command: "logout", Description: botmsg.Text(lang, botmsg.KindLogoutCommand, nil)},
			},
			Scope:        &models.BotCommandScopeAllPrivateChats{},
			LanguageCode: lang,
		})
		if err != nil {
			h.log.Warn("telegram setMyCommands failed", "lang", lang, "err", err)
		}
	}
}

func isGroup(t models.ChatType) bool {
	return t == models.ChatTypeGroup || t == models.ChatTypeSupergroup
}

// handle must stay fast: it runs on the library's single polling worker. Keys are chat IDs for
// groups (negative) and user IDs for private chats (positive), so they never collide.
func (h *handler) handle(ctx context.Context, b *tgbot.Bot, u *models.Update) {
	h.trace(ctx, u)
	switch {
	case u.Message != nil:
		m := u.Message
		switch {
		case m.Chat.Type == models.ChatTypePrivate:
			h.queues.Submit(ctx, m.Chat.ID, func(ctx context.Context) { h.onMessage(ctx, b, m) })
		case isGroup(m.Chat.Type):
			h.queues.Submit(ctx, m.Chat.ID, func(ctx context.Context) { h.onGroupUpdate(ctx, b, u) })
		}
	case u.EditedMessage != nil:
		if m := u.EditedMessage; isGroup(m.Chat.Type) {
			h.queues.Submit(ctx, m.Chat.ID, func(ctx context.Context) { h.onGroupEdit(ctx, m) })
		}
	case u.CallbackQuery != nil:
		q := u.CallbackQuery
		h.queues.Submit(ctx, q.From.ID, func(ctx context.Context) { h.onCallback(ctx, b, q) })
	case u.MyChatMember != nil:
		switch t := u.MyChatMember.Chat.Type; {
		case isGroup(t):
			h.queues.Submit(ctx, u.MyChatMember.Chat.ID, func(ctx context.Context) { h.onGroupUpdate(ctx, b, u) })
		case t == models.ChatTypeChannel:
			h.queues.Submit(ctx, u.MyChatMember.Chat.ID, func(ctx context.Context) { h.onChannelMembership(ctx, u.MyChatMember) })
		}
	case u.ChatMember != nil:
		if isGroup(u.ChatMember.Chat.Type) {
			h.queues.Submit(ctx, u.ChatMember.Chat.ID, func(ctx context.Context) { h.onGroupUpdate(ctx, b, u) })
		}
	case u.ChatJoinRequest != nil:
		if isGroup(u.ChatJoinRequest.Chat.Type) {
			h.queues.Submit(ctx, u.ChatJoinRequest.Chat.ID, func(ctx context.Context) { h.onGroupUpdate(ctx, b, u) })
		}
	}
}

func (h *handler) trace(ctx context.Context, u *models.Update) {
	if !h.log.Enabled(ctx, logx.LevelTrace) {
		return
	}
	if m := privateMessage(u); m != nil {
		var from int64
		if m.From != nil {
			from = m.From.ID
		}
		h.log.Log(ctx, logx.LevelTrace, "telegram update received", "update_id", u.ID, "from", from,
			"forwarded", m.ForwardOrigin != nil, "text_len", len(m.Text)+len(m.Caption))
		return
	}
	if q := u.CallbackQuery; q != nil {
		h.log.Log(ctx, logx.LevelTrace, "telegram update received", "update_id", u.ID, "from", q.From.ID,
			"forwarded", false, "text_len", len(q.Data))
		return
	}
	raw, err := json.Marshal(u)
	if err != nil {
		raw = []byte(err.Error())
	}
	h.log.Log(ctx, logx.LevelTrace, "telegram update received", "update_id", u.ID, "update", json.RawMessage(telegram.Redact(string(raw))))
}

func privateMessage(u *models.Update) *models.Message {
	for _, m := range []*models.Message{u.Message, u.EditedMessage} {
		if m != nil && m.Chat.Type == models.ChatTypePrivate {
			return m
		}
	}
	return nil
}
