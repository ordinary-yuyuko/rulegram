package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/backoff"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/queue"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

const (
	ActionDeleteMessage        = "delete_message"
	ActionKick                 = "kick"
	ActionBan                  = "ban"
	ActionMute                 = "mute"
	ActionSendMessage          = "send_message"
	ActionDMAdmins             = "dm_admins"
	ActionApproveJoinRequest   = "approve_join_request"
	ActionDeclineJoinRequest   = "decline_join_request"
	ActionDeleteServiceMessage = "delete_service_message"
	ActionDeleteSentMessage    = "delete_sent_message"
)

const (
	ResultOK          = store.ActionResultOK
	ResultFailed      = store.ActionResultFailed
	ResultUndelivered = store.ActionResultUndelivered
	ResultRateLimited = store.ActionResultRateLimited
	ResultDryRun      = "dry_run"
)

const (
	ReasonTargetUnsupported = "target_unsupported"
	ReasonEmptyContent      = "empty_content"
	ReasonNoRecipient       = "no_recipient"
	ReasonRateLimited       = "rate_limited"
	ReasonServiceBotChanged = "service_bot_changed"
)

const (
	GroupTypeGroup      = "group"
	GroupTypeSupergroup = "supergroup"
)

func IsPermission(reason string) bool {
	switch reason {
	case telegram.ReasonNotAdmin, telegram.ReasonNoDeleteRight, telegram.ReasonNoRestrictRight,
		telegram.ReasonNoInviteRight, telegram.ReasonNoSendRight:
		return true
	}
	return false
}

type Telegram interface {
	DeleteMessage(ctx context.Context, chatID int64, messageID int) error
	RemoveMember(ctx context.Context, chatID, userID int64) error
	BanMember(ctx context.Context, chatID, userID int64) error
	BanSenderChat(ctx context.Context, chatID, senderChatID int64) error
	MuteMember(ctx context.Context, chatID, userID int64, until time.Time) error
	SendText(ctx context.Context, chatID int64, m telegram.OutMessage) (int, error)
	ApproveJoinRequest(ctx context.Context, chatID, userID int64) error
	DeclineJoinRequest(ctx context.Context, chatID, userID int64) error
}

type Ref struct{ BotID, Epoch int64 }

type Resolver interface {
	Resolve(ctx context.Context, groupID int64, ref Ref) (Telegram, int64, error)
}

var errNotCurrent = errors.New("actions: service bot changed")

type Options struct {
	DB            *gorm.DB
	KV            *kv.Store
	Bots          Resolver
	Queue         queue.Queue
	DefaultLocale string
	Clock         func() time.Time
	CallTimeout   time.Duration
	SendWindow    time.Duration
	DMWindow      time.Duration
	Log           *slog.Logger
	Sleep         backoff.Sleeper
}

type Service struct{ o Options }

func New(o Options) *Service {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.CallTimeout == 0 {
		o.CallTimeout = 5 * time.Second
	}
	if o.SendWindow == 0 {
		o.SendWindow = time.Minute
	}
	if o.DMWindow == 0 {
		o.DMWindow = time.Minute
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Sleep == nil {
		o.Sleep = backoff.Sleep
	}
	return &Service{o: o}
}

type GroupInfo struct {
	ID               int64
	ChatID           int64
	Type             string
	Title            string
	MuteChannelAsBan bool
}

type Source struct {
	Kind          string
	BlueprintID   int64
	BlueprintName string
	Version       int
	NodeID        string
	NodeName      string
	TaskID        string
	ServiceKind   string
}

type Target struct {
	ID        int64
	Name      string
	IsChannel bool
}

type Mention struct {
	TgID      int64
	Name      string
	Username  string
	IsChannel bool
	Source    string
}

const (
	MentionEvent  = "event"
	MentionAdmins = "admins"
	MentionFixed  = "fixed"
)

type Message struct {
	Mentions    []Mention
	Text        string
	ReplyTo     int
	DeleteAfter int
}

type Recipient struct {
	TgID     int64
	Name     string
	Language string
}

type DM struct {
	Recipients   []Recipient
	Text         string
	AboutURL     string
	AboutDeleted bool
	RecordURL    string
}

type Request struct {
	Action    string
	Group     GroupInfo
	BotID     int64
	Epoch     int64
	OwnerTgID int64
	Source    Source
	Target    *Target
	MessageID int
	Seconds   int
	Message   *Message
	DM        *DM
}

type RecipientResult struct {
	Recipient

	Result   string
	Reason   string
	Raw      string
	Merged   int
	Text     string
	Attempts []Attempt
}

type Result struct {
	Result        string
	Reason        string
	Raw           string
	Effective     string
	SentMessageID int
	Truncated     bool
	Text          string
	Entities      []telegram.Entity
	Recipients    []RecipientResult
	Attempts      []Attempt
}

func (s *Service) Do(ctx context.Context, req Request) Result {
	if req.Action == ActionDMAdmins {
		return s.doDM(ctx, req)
	}
	res := s.do(ctx, req)
	if res.Reason == ReasonServiceBotChanged {
		return res
	}
	s.writeLog(ctx, req, res, nil)
	if req.Action == ActionSendMessage && res.Result == ResultOK && req.Message != nil && req.Message.DeleteAfter > 0 {
		s.scheduleDelete(ctx, req, res.SentMessageID)
	}
	return res
}

func (s *Service) scheduleDelete(ctx context.Context, req Request, messageID int) {
	p := queue.DeletePayload{GroupID: req.Group.ID, BotID: req.BotID, Epoch: req.Epoch, MessageID: messageID, Action: ActionDeleteSentMessage}
	if src := req.Source; src.Kind == "" || src.Kind == store.ActionSourceBlueprint {
		p.Blueprint = &queue.DeleteSource{ID: src.BlueprintID, Name: src.BlueprintName, Version: src.Version,
			NodeID: src.NodeID, NodeName: src.NodeName, TaskID: src.TaskID}
	}
	b, err := json.Marshal(p)
	if err == nil && s.o.Queue == nil {
		err = errors.New("no queue")
	}
	if err == nil {
		err = s.o.Queue.Enqueue(ctx, queue.Task{ID: queue.DeleteTaskID(req.Group.ID, req.BotID, messageID), Type: queue.TaskTypeDelete,
			Payload: b, Delay: time.Duration(req.Message.DeleteAfter) * time.Second})
	}
	if err != nil {
		s.o.Log.ErrorContext(ctx, "schedule delete of sent message failed", "group_id", req.Group.ID, "message_id", messageID, "err", err)
	}
}

func (s *Service) do(ctx context.Context, req Request) Result {
	var out *Composed
	if req.Action == ActionSendMessage {
		var m Message
		if req.Message != nil {
			m = *req.Message
		}
		if len(m.Mentions) == 0 && strings.TrimSpace(m.Text) == "" {
			return Result{Result: ResultFailed, Reason: ReasonEmptyContent}
		}
		ok, err := s.allowSend(ctx, req.Group.ID)
		if err != nil {
			s.o.Log.ErrorContext(ctx, "send rate limit check failed", "group_id", req.Group.ID, "err", err)
		} else if !ok {
			return Result{Result: ResultRateLimited, Reason: ReasonRateLimited}
		}
		c := ComposeGroup(m.Mentions, m.Text)
		out = &c
	}
	isChannel := req.Target != nil && req.Target.IsChannel
	ch := chooseCall(req.Action, isChannel, req.Group.Type, req.Group.MuteChannelAsBan)
	if ch.Reason != "" {
		return Result{Result: ResultFailed, Reason: ch.Reason}
	}
	sent, attempts, err := s.callRetrying(ctx, ch, req, out)
	if errors.Is(err, errNotCurrent) {
		return Result{Result: ResultFailed, Reason: ReasonServiceBotChanged, Attempts: attempts}
	}
	if err == nil {
		res := Result{Result: ResultOK, Effective: ch.Effective, SentMessageID: sent, Attempts: attempts}
		if out != nil {
			res.Truncated = out.Truncated
		}
		return res
	}
	res := classify(ch, err)
	res.Attempts = attempts
	return res
}

func classify(ch choice, err error) Result {
	reason, raw := telegram.ClassifyAction(ch.Call, err)
	switch {
	case reason == telegram.ReasonGone && ch.Call == telegram.CallDelete:
		return Result{Result: ResultOK, Effective: ch.Effective}
	case reason == telegram.ReasonNotStarted || reason == telegram.ReasonBlocked || reason == telegram.ReasonDeactivated:
		return Result{Result: ResultUndelivered, Reason: reason, Raw: raw}
	}
	return Result{Result: ResultFailed, Reason: reason, Raw: raw, Effective: ch.Effective}
}

func (s *Service) call(ctx context.Context, tg Telegram, c telegram.Call, req Request, out *Composed) (int, error) {
	chat := req.Group.ChatID
	var target int64
	if req.Target != nil {
		target = req.Target.ID
	}
	switch c {
	case telegram.CallDelete:
		return 0, tg.DeleteMessage(ctx, chat, req.MessageID)
	case telegram.CallRemove:
		return 0, tg.RemoveMember(ctx, chat, target)
	case telegram.CallBan:
		return 0, tg.BanMember(ctx, chat, target)
	case telegram.CallBanSenderChat:
		return 0, tg.BanSenderChat(ctx, chat, target)
	case telegram.CallMute:
		return 0, tg.MuteMember(ctx, chat, target, muteUntil(s.o.Clock(), req.Seconds))
	case telegram.CallApprove:
		return 0, tg.ApproveJoinRequest(ctx, chat, target)
	case telegram.CallDecline:
		return 0, tg.DeclineJoinRequest(ctx, chat, target)
	case telegram.CallSendGroup:
		return tg.SendText(ctx, chat, telegram.OutMessage{Text: out.Text, Entities: out.Entities, ReplyTo: req.Message.ReplyTo})
	case telegram.CallSendPrivate:
		return tg.SendText(ctx, target, telegram.OutMessage{Text: out.Text})
	}
	return 0, fmt.Errorf("actions: no call for %v", c)
}

func (s *Service) doDM(ctx context.Context, req Request) Result {
	var dm DM
	if req.DM != nil {
		dm = *req.DM
	}
	if len(dm.Recipients) == 0 {
		res := Result{Result: ResultFailed, Reason: ReasonNoRecipient}
		s.writeLog(ctx, req, res, nil)
		return res
	}
	res := Result{Result: ResultFailed}
	changed := false
	for _, r := range dm.Recipients {
		rr, truncated := s.dmOne(ctx, req, dm, r)
		res.Truncated = res.Truncated || truncated
		res.Recipients = append(res.Recipients, rr)
		if rr.Reason == ReasonServiceBotChanged {
			changed = true
			continue
		}
		s.writeLog(ctx, req, Result{}, &rr)
		if rr.Result != ResultFailed {
			res.Result = ResultOK
		}
	}
	if changed {
		res.Result, res.Reason, res.Raw = ResultFailed, ReasonServiceBotChanged, ""
		return res
	}
	if res.Result == ResultFailed {
		res.Reason, res.Raw = res.Recipients[0].Reason, res.Recipients[0].Raw
	}
	return res
}

func (s *Service) dmOne(ctx context.Context, req Request, dm DM, r Recipient) (RecipientResult, bool) {
	rr := RecipientResult{Recipient: r}
	ok, merged, err := s.reserveDM(ctx, req.Group.ID, r.TgID)
	if err != nil {
		s.o.Log.ErrorContext(ctx, "dm rate limit check failed", "group_id", req.Group.ID, "err", err)
	} else if !ok {
		rr.Result, rr.Reason = ResultRateLimited, ReasonRateLimited
		return rr, false
	}
	rr.Merged = merged
	lang := r.Language
	if lang == "" {
		lang = s.o.DefaultLocale
	}
	out := ComposeDM(DMParts{Lang: lang, GroupTitle: req.Group.Title, BlueprintName: req.Source.BlueprintName, Body: dm.Text,
		AboutURL: dm.AboutURL, AboutDeleted: dm.AboutDeleted, RecordURL: dm.RecordURL, Merged: merged})
	ch := choice{Call: telegram.CallSendPrivate}
	one := req
	one.Target = &Target{ID: r.TgID, Name: r.Name}
	_, attempts, err := s.callRetrying(ctx, ch, one, &out)
	rr.Attempts = attempts
	if errors.Is(err, errNotCurrent) {
		rr.Result, rr.Reason = ResultFailed, ReasonServiceBotChanged
		return rr, false
	}
	if err != nil {
		c := classify(ch, err)
		rr.Result, rr.Reason, rr.Raw = c.Result, c.Reason, c.Raw
		return rr, false
	}
	rr.Result = ResultOK
	return rr, out.Truncated
}
