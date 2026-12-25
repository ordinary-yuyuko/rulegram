package telegram

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/go-telegram/bot"
)

func badRequest(desc string) error { return fmt.Errorf("%w, %s", bot.ErrorBadRequest, desc) }
func forbidden(desc string) error  { return fmt.Errorf("%w, %s", bot.ErrorForbidden, desc) }

func TestClassifyAction(t *testing.T) {
	cases := []struct {
		name string
		call Call
		err  error
		want string
	}{
		{"delete gone", CallDelete, badRequest("Bad Request: message to delete not found"), ReasonGone},
		{"cant delete", CallDelete, badRequest("Bad Request: message can't be deleted"), ReasonNoDeleteRight},
		{"cant delete for everyone", CallDelete, badRequest("Bad Request: message can't be deleted for everyone"), ReasonNoDeleteRight},
		{"restrict rights", CallMute, badRequest("Bad Request: not enough rights to restrict/unrestrict chat member"), ReasonNoRestrictRight},
		{"join rights", CallApprove, badRequest("Bad Request: not enough rights to manage chat join requests"), ReasonNoInviteRight},
		{"send rights", CallSendGroup, badRequest("Bad Request: not enough rights to send text messages to the chat"), ReasonNoSendRight},
		{"inviter", CallRemove, badRequest("Bad Request: need to be inviter of a user to kick it from a basic group"), ReasonNoRestrictRight},
		{"chat admin required", CallBan, badRequest("Bad Request: CHAT_ADMIN_REQUIRED"), ReasonNotAdmin},
		{"target admin", CallBan, badRequest("Bad Request: user is an administrator of the chat"), ReasonTargetIsAdmin},
		{"owner", CallRemove, badRequest("Bad Request: can't remove chat owner"), ReasonTargetIsAdmin},
		{"restrict self", CallMute, badRequest("Bad Request: can't restrict self"), ReasonTargetIsAdmin},
		{"unrestrict self", CallMute, badRequest("Bad Request: can't unrestrict self"), ReasonTargetIsAdmin},
		{"user not found", CallBan, badRequest("Bad Request: user not found"), ReasonGone},
		{"member not found", CallMute, badRequest("Bad Request: member not found"), ReasonGone},
		{"not participant", CallRemove, badRequest("Bad Request: USER_NOT_PARTICIPANT"), ReasonGone},
		{"participant invalid", CallBan, badRequest("Bad Request: PARTICIPANT_ID_INVALID"), ReasonGone},
		{"requester missing", CallApprove, badRequest("Bad Request: HIDE_REQUESTER_MISSING"), ReasonGone},
		{"already participant", CallDecline, badRequest("Bad Request: USER_ALREADY_PARTICIPANT"), ReasonGone},
		{"only supergroups", CallMute, badRequest("Bad Request: method is available only in supergroups"), ReasonChatUnsupported},
		{"only supergroup and channel", CallRemove, badRequest("Bad Request: method is available only in supergroup and channel chats"), ReasonChatUnsupported},
		{"ban chats basic", CallBanSenderChat, badRequest("Bad Request: can't ban chats in basic groups"), ReasonChatUnsupported},
		{"restrict basic", CallMute, badRequest("Bad Request: can't restrict users in basic group chats"), ReasonChatUnsupported},
		{"kicked", CallSendGroup, forbidden("Forbidden: bot was kicked from the supergroup chat"), ReasonBotNotInChat},
		{"not member", CallDelete, forbidden("Forbidden: bot is not a member of the group chat"), ReasonBotNotInChat},
		{"deleted", CallSendGroup, forbidden("Forbidden: the group chat was deleted"), ReasonBotNotInChat},
		{"not in chat", CallBan, badRequest("Bad Request: not in the chat"), ReasonBotNotInChat},
		{"chat not found group", CallSendGroup, badRequest("Bad Request: chat not found"), ReasonBotNotInChat},
		{"chat not found private", CallSendPrivate, badRequest("Bad Request: chat not found"), ReasonNotStarted},
		{"cant initiate", CallSendPrivate, forbidden("Forbidden: bot can't initiate conversation with a user"), ReasonNotStarted},
		{"blocked", CallSendPrivate, forbidden("Forbidden: bot was blocked by the user"), ReasonBlocked},
		{"deactivated", CallSendPrivate, forbidden("Forbidden: user is deactivated"), ReasonDeactivated},
		{"case insensitive", CallDelete, badRequest("Bad Request: MESSAGE TO DELETE NOT FOUND"), ReasonGone},
		{"rate limited", CallSendGroup, &bot.TooManyRequestsError{Message: "Too Many Requests", RetryAfter: 3}, ReasonTelegramRateLimited},
		{"5xx", CallBan, errors.New("error response from telegram for method banChatMember, 502 Bad Gateway"), ReasonTelegramUnavailable},
		{"network", CallBan, fmt.Errorf("error do request for method banChatMember, %w", errors.New("connection refused")), ReasonTelegramUnavailable},
		{"deadline", CallDelete, fmt.Errorf("error do request for method deleteMessage, %w", context.DeadlineExceeded), ReasonTelegramUnavailable},
		{"migrate", CallSendGroup, &bot.MigrateError{Message: "bad request: group chat was upgraded", MigrateToChatID: -1001}, ReasonOther},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, _ := ClassifyAction(c.call, c.err)
			if got != c.want {
				t.Errorf("ClassifyAction(%v, %v) = %q, want %q", c.call, c.err, got, c.want)
			}
		})
	}
}

func TestClassifyActionUnknownKeepsRaw(t *testing.T) {
	err := badRequest("Bad Request: something new happened")
	reason, raw := ClassifyAction(CallBan, err)
	if reason != ReasonOther || raw != "Bad Request: something new happened" {
		t.Errorf("got %q %q", reason, raw)
	}
	if _, raw := ClassifyAction(CallBan, badRequest("Bad Request: user not found")); raw != "" {
		t.Errorf("raw for known reason = %q", raw)
	}
}

func TestClassifyActionRightsByCall(t *testing.T) {
	err := badRequest("Bad Request: not enough rights for this")
	want := map[Call]string{
		CallDelete:        ReasonNoDeleteRight,
		CallRemove:        ReasonNoRestrictRight,
		CallBan:           ReasonNoRestrictRight,
		CallBanSenderChat: ReasonNoRestrictRight,
		CallMute:          ReasonNoRestrictRight,
		CallApprove:       ReasonNoInviteRight,
		CallDecline:       ReasonNoInviteRight,
		CallSendGroup:     ReasonNoSendRight,
		CallSendPrivate:   ReasonNoSendRight,
	}
	for call, w := range want {
		if got, _ := ClassifyAction(call, err); got != w {
			t.Errorf("call %v: got %q, want %q", call, got, w)
		}
	}
}

func TestRetryAfter(t *testing.T) {
	cases := []struct {
		name string
		err  error
		d    time.Duration
		ok   bool
	}{
		{"with retry_after", &bot.TooManyRequestsError{Message: "Too Many Requests", RetryAfter: 3}, 3 * time.Second, true},
		{"without retry_after", &bot.TooManyRequestsError{Message: "Too Many Requests"}, 0, true},
		{"wrapped", fmt.Errorf("send: %w", &bot.TooManyRequestsError{Message: "Too Many Requests", RetryAfter: 2}), 2 * time.Second, true},
		{"other", badRequest("Bad Request: user not found"), 0, false},
		{"nil", nil, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, ok := RetryAfter(c.err)
			if d != c.d || ok != c.ok {
				t.Errorf("RetryAfter(%v) = %s %v, want %s %v", c.err, d, ok, c.d, c.ok)
			}
		})
	}
}

func TestClassifyActionUnauthorized(t *testing.T) {
	err := fmt.Errorf("%w, %s", bot.ErrorUnauthorized, "Unauthorized")
	for _, call := range []Call{CallDelete, CallBan, CallSendGroup, CallSendPrivate} {
		if got, raw := ClassifyAction(call, err); got != "token_invalid" || raw != "" {
			t.Errorf("call %v: got %q %q, want token_invalid", call, got, raw)
		}
	}
}
