package telegram

import (
	"errors"
	"strings"
	"time"

	"github.com/go-telegram/bot"
)

type Call int

const (
	CallDelete Call = iota
	CallRemove
	CallBan
	CallBanSenderChat
	CallMute
	CallSendGroup
	CallSendPrivate
	CallApprove
	CallDecline
)

const (
	ReasonNotAdmin            = "not_admin"
	ReasonNoDeleteRight       = "no_delete_right"
	ReasonNoRestrictRight     = "no_restrict_right"
	ReasonNoInviteRight       = "no_invite_right"
	ReasonNoSendRight         = "no_send_right"
	ReasonTargetIsAdmin       = "target_is_admin"
	ReasonGone                = "gone"
	ReasonChatUnsupported     = "chat_unsupported"
	ReasonBotNotInChat        = "bot_not_in_chat"
	ReasonNotStarted          = "not_started"
	ReasonBlocked             = "blocked"
	ReasonDeactivated         = "deactivated"
	ReasonTelegramRateLimited = "telegram_rate_limited"
	ReasonTelegramUnavailable = "telegram_unavailable"
	ReasonOther               = "other"
	ReasonTokenInvalid        = "token_invalid"
)

const reasonRight = "\x00right"

// The table matches Telegram's description text, which is not a documented contract: a rewording
// lands in "other". Keep the table here only and check classify_action_test.go before changing it.
// "message can't be deleted" counts as a missing right because Telegram answers the same text for
// a message older than 48 hours; milestone 6's /mark has to tell the two apart.
var actionTable = []struct {
	needle string
	reason string
}{
	{"message to delete not found", ReasonGone},
	{"message can't be deleted", reasonRight},
	{"not enough rights", reasonRight},
	{"need to be inviter of a user to kick it from a basic group", reasonRight},
	{"chat_admin_required", ReasonNotAdmin},
	{"user is an administrator of the chat", ReasonTargetIsAdmin},
	{"can't remove chat owner", ReasonTargetIsAdmin},
	{"can't restrict self", ReasonTargetIsAdmin},
	{"can't unrestrict self", ReasonTargetIsAdmin},
	{"user not found", ReasonGone},
	{"member not found", ReasonGone},
	{"user_not_participant", ReasonGone},
	{"participant_id_invalid", ReasonGone},
	{"hide_requester_missing", ReasonGone},
	{"user_already_participant", ReasonGone},
	{"method is available only in supergroups", ReasonChatUnsupported},
	{"method is available only in supergroup and channel chats", ReasonChatUnsupported},
	{"can't ban chats in basic groups", ReasonChatUnsupported},
	{"can't restrict users in basic group chats", ReasonChatUnsupported},
	{"bot was kicked from", ReasonBotNotInChat},
	{"bot is not a member of", ReasonBotNotInChat},
	{"the group chat was deleted", ReasonBotNotInChat},
	{"not in the chat", ReasonBotNotInChat},
	{"bot can't initiate conversation with a user", ReasonNotStarted},
	{"bot was blocked by the user", ReasonBlocked},
	{"user is deactivated", ReasonDeactivated},
	{"chat not found", ""},
}

func rightFor(call Call) string {
	switch call {
	case CallDelete:
		return ReasonNoDeleteRight
	case CallRemove, CallBan, CallBanSenderChat, CallMute:
		return ReasonNoRestrictRight
	case CallApprove, CallDecline:
		return ReasonNoInviteRight
	case CallSendGroup, CallSendPrivate:
		return ReasonNoSendRight
	default:
		return ReasonNoSendRight
	}
}

func RetryAfter(err error) (time.Duration, bool) {
	var tmr *bot.TooManyRequestsError
	if !errors.As(err, &tmr) {
		return 0, false
	}
	return time.Duration(tmr.RetryAfter) * time.Second, true
}

func ClassifyAction(call Call, err error) (reason string, raw string) {
	if _, ok := errors.AsType[*bot.TooManyRequestsError](err); ok {
		return ReasonTelegramRateLimited, ""
	}
	if _, ok := errors.AsType[*bot.MigrateError](err); ok {
		return ReasonOther, err.Error()
	}
	if errors.Is(err, bot.ErrorUnauthorized) {
		return ReasonTokenInvalid, ""
	}
	if !errors.Is(err, bot.ErrorBadRequest) && !errors.Is(err, bot.ErrorForbidden) &&
		!errors.Is(err, bot.ErrorUnauthorized) && !errors.Is(err, bot.ErrorNotFound) && !errors.Is(err, bot.ErrorConflict) {
		return ReasonTelegramUnavailable, ""
	}
	desc := strings.ToLower(err.Error())
	for _, row := range actionTable {
		if !strings.Contains(desc, row.needle) {
			continue
		}
		switch row.reason {
		case reasonRight:
			return rightFor(call), ""
		case "":
			if call == CallSendPrivate {
				return ReasonNotStarted, ""
			}
			return ReasonBotNotInChat, ""
		}
		return row.reason, ""
	}
	return ReasonOther, description(err)
}

func description(err error) string {
	msg := err.Error()
	for _, s := range []error{bot.ErrorBadRequest, bot.ErrorForbidden, bot.ErrorUnauthorized, bot.ErrorNotFound, bot.ErrorConflict} {
		if errors.Is(err, s) {
			return strings.TrimPrefix(msg, s.Error()+", ")
		}
	}
	return msg
}
