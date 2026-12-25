package ops

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/userbots"
)

type ServiceBotOwner struct {
	TelegramID  int64   `json:"telegram_id"`
	DisplayName *string `json:"display_name" nullable:"true"`
}

type ServiceBotCurrent struct {
	Kind             string           `json:"kind" enum:"instance,user"`
	BotID            *int64           `json:"bot_id" nullable:"true"`
	Username         *string          `json:"username" nullable:"true"`
	Name             *string          `json:"name" nullable:"true"`
	Owner            *ServiceBotOwner `json:"owner,omitempty" required:"false" doc:"absent for the instance bot, or when not known"`
	Status           *string          `json:"status" nullable:"true" doc:"one of present, left"`
	IsAdmin          *bool            `json:"is_admin" nullable:"true" doc:"null when not known"`
	ReadsAllMessages *bool            `json:"reads_all_messages" nullable:"true" doc:"null when not known"`
	DMLink           *string          `json:"dm_link" nullable:"true"`
}

type ServiceBotCandidate struct {
	Kind       string  `json:"kind" enum:"instance,user"`
	BotID      *int64  `json:"bot_id" nullable:"true"`
	Username   *string `json:"username" nullable:"true"`
	Name       *string `json:"name" nullable:"true"`
	Selectable bool    `json:"selectable"`
	Why        *string `json:"why" nullable:"true" doc:"one of instance_not_granted, bot_missing, bot_disabled, registrant_banned, token_invalid, occupied, bot_absent, not_allowed"`
}

type ServiceBotMainBot struct {
	Status string `json:"status" enum:"present,left"`
}

type ServiceBotBody struct {
	Current          *ServiceBotCurrent    `json:"current,omitempty" required:"false" doc:"absent when none is chosen or it was unbound"`
	Implicit         bool                  `json:"implicit" doc:"An allowlisted group that never chose one uses the instance bot"`
	Serving          bool                  `json:"serving"`
	NotServingReason *string               `json:"not_serving_reason" nullable:"true" doc:"one of not_admitted, main_bot_absent, none_selected, unbound, instance_not_granted, bot_missing, bot_disabled, registrant_banned, token_invalid, occupied, bot_absent, not_allowed"`
	UnboundReason    *string               `json:"unbound_reason" nullable:"true" doc:"one of manual, registrant, grant_off, lost_admin, disabled, registrant_banned, dead_binding, transferred, deleted, group_purged, group_merged"`
	UnboundAt        *time.Time            `json:"unbound_at" nullable:"true"`
	MainBot          ServiceBotMainBot     `json:"main_bot"`
	Candidates       []ServiceBotCandidate `json:"candidates"`
}

type ServiceBotOutput struct{ Body ServiceBotBody }

type SetServiceBotInput struct {
	GroupID int64 `path:"group_id"`
	Body    struct {
		Kind  string `json:"kind" enum:"instance,user"`
		BotID *int64 `json:"bot_id" required:"true" nullable:"true" doc:"null for the instance bot"`
	}
}

type DelegationBody struct {
	Enabled bool `json:"enabled"`
}

type SetDelegationInput struct {
	GroupID int64 `path:"group_id"`
	Body    DelegationBody
}

type DelegationOutput struct{ Body DelegationBody }

func optStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func serviceBotBody(v userbots.View, bot BotStatus) ServiceBotBody {
	b := ServiceBotBody{
		Implicit: v.Implicit, Serving: v.Serving, NotServingReason: optStr(v.NotServingReason),
		UnboundReason: v.UnboundReason, UnboundAt: v.UnboundAt,
		MainBot:    ServiceBotMainBot{Status: v.MainBotStatus},
		Candidates: make([]ServiceBotCandidate, 0, len(v.Candidates)),
	}
	if c := v.Current; c != nil {
		cur := &ServiceBotCurrent{Kind: c.Kind, BotID: c.BotID, Username: optStr(c.Username), Name: optStr(c.Name),
			Status: optStr(c.Status), IsAdmin: c.IsAdmin, ReadsAllMessages: c.ReadsAllMessages, DMLink: optStr(c.DMLink)}
		if c.Owner != nil {
			cur.Owner = &ServiceBotOwner{TelegramID: c.Owner.TelegramID, DisplayName: c.Owner.DisplayName}
		}
		if c.Kind == store.ServiceBotKindInstance {
			cur.Username = serviceBotUsername(c.Kind, bot)
			reads := bot.CanReadAllGroupMessages
			cur.ReadsAllMessages = &reads
			if cur.Username != nil {
				link := "https://t.me/" + *cur.Username
				cur.DMLink = &link
			}
		}
		b.Current = cur
	}
	for _, c := range v.Candidates {
		item := ServiceBotCandidate{Kind: c.Kind, BotID: c.BotID, Username: optStr(c.Username), Name: optStr(c.Name),
			Selectable: c.Selectable, Why: optStr(c.Why)}
		if c.Kind == store.ServiceBotKindInstance {
			item.Username = serviceBotUsername(c.Kind, bot)
		}
		b.Candidates = append(b.Candidates, item)
	}
	return b
}

func RegisterServiceBot(api huma.API, ubs *userbots.Service, grp *groups.Service, bot BotStatus) {
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusServiceUnavailable}
	op := func(id, method, path, summary, action string, extra ...int) huma.Operation {
		return Action(huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary,
			Tags: []string{"groups"}, Errors: append(append([]int{}, errs...), extra...),
		}, action)
	}
	view := func(ctx context.Context, groupID int64) (*ServiceBotOutput, error) {
		v, err := ubs.View(ctx, groupID)
		if err != nil {
			return nil, mapErr(err)
		}
		return &ServiceBotOutput{Body: serviceBotBody(v, bot)}, nil
	}

	huma.Register(api, op("getGroupServiceBot", http.MethodGet, "/api/groups/{group_id}/service-bot", "Get the group service bot and the candidates", authz.ActionGroupView),
		func(ctx context.Context, in *GroupPathInput) (*ServiceBotOutput, error) {
			return view(ctx, in.GroupID)
		})

	huma.Register(api, op("setGroupServiceBot", http.MethodPut, "/api/groups/{group_id}/service-bot", "Choose or change the group service bot", authz.ActionGroupServiceBotManage,
		http.StatusConflict, http.StatusUnprocessableEntity),
		func(ctx context.Context, in *SetServiceBotInput) (*ServiceBotOutput, error) {
			c, _ := Caller(ctx)
			err := ubs.Select(ctx, in.GroupID, userbots.Actor{TelegramID: c.TelegramID, IsRoot: c.IsRoot},
				userbots.Choice{Kind: in.Body.Kind, BotID: in.Body.BotID})
			if err != nil {
				return nil, mapErr(err)
			}
			return view(ctx, in.GroupID)
		})

	huma.Register(api, op("clearGroupServiceBot", http.MethodDelete, "/api/groups/{group_id}/service-bot", "Unbind the group service bot", authz.ActionGroupServiceBotManage),
		func(ctx context.Context, in *GroupPathInput) (*ServiceBotOutput, error) {
			c, _ := Caller(ctx)
			if err := ubs.Unbind(ctx, in.GroupID, userbots.ReasonManual, c.TelegramID); err != nil {
				return nil, mapErr(err)
			}
			return view(ctx, in.GroupID)
		})

	huma.Register(api, op("setServiceBotDelegation", http.MethodPut, "/api/groups/{group_id}/service-bot-delegation", "Allow or stop admins changing the group service bot", authz.ActionGroupServiceBotDelegate),
		func(ctx context.Context, in *SetDelegationInput) (*DelegationOutput, error) {
			if err := grp.SetServiceBotDelegation(ctx, in.GroupID, in.Body.Enabled); err != nil {
				return nil, mapErr(err)
			}
			return &DelegationOutput{Body: in.Body}, nil
		})

	huma.Register(api, op("setSendNodesDelegation", http.MethodPut, "/api/groups/{group_id}/send-nodes-delegation", "Allow or stop admins' changes to send nodes taking effect without the group owner", authz.ActionGroupServiceBotDelegate),
		func(ctx context.Context, in *SetDelegationInput) (*DelegationOutput, error) {
			if err := grp.SetSendNodesDelegation(ctx, in.GroupID, in.Body.Enabled); err != nil {
				return nil, mapErr(err)
			}
			return &DelegationOutput{Body: in.Body}, nil
		})
}
