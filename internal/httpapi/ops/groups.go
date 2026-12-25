package ops

import (
	"context"
	"math"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/recordexports"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type AddedBy struct {
	TelegramID  int64  `json:"telegram_id"`
	DisplayName string `json:"display_name"`
}

func addedBy(id *int64, name *string) *AddedBy {
	if id == nil {
		return nil
	}
	a := &AddedBy{TelegramID: *id}
	if name != nil {
		a.DisplayName = *name
	}
	return a
}

type MyGroupItem struct {
	ID        int64      `json:"id"`
	ChatID    int64      `json:"chat_id"`
	Title     string     `json:"title"`
	Type      string     `json:"type" enum:"group,supergroup"`
	AdminType string     `json:"admin_type" enum:"owner,admin"`
	Serving   bool       `json:"serving"`
	BotStatus string     `json:"bot_status" enum:"present,left" doc:"left: listed from the admin list kept when the main bot left; the group itself stays closed until the main bot is back"`
	LeftAt    *time.Time `json:"left_at" nullable:"true"`
}

type MyGroupsOutput struct {
	Body struct {
		Items []MyGroupItem `json:"items"`
	}
}

type GroupAdminItem struct {
	TelegramID  int64   `json:"telegram_id"`
	DisplayName string  `json:"display_name"`
	AdminType   string  `json:"admin_type" enum:"owner,admin"`
	Username    *string `json:"username" nullable:"true"`
}

type GroupSettingsBody struct {
	DeleteServiceMessages []string `json:"delete_service_messages" nullable:"false" enum:"join,leave,pin,chat_info,video_chat,auto_delete_timer" doc:"Service message kinds the bot deletes"`
	MuteChannelAsBan      bool     `json:"mute_channel_as_ban" nullable:"false" doc:"Ban a channel identity when a blueprint mutes it"`
}

type GroupSettingsInputBody struct {
	DeleteServiceMessages []string `json:"delete_service_messages" nullable:"false" enum:"join,leave,pin,chat_info,video_chat,auto_delete_timer" doc:"Service message kinds the bot deletes"`
	MuteChannelAsBan      *bool    `json:"mute_channel_as_ban" nullable:"false" doc:"Ban a channel identity when a blueprint mutes it"`
}

type SetGroupSettingsInput struct {
	GroupID int64 `path:"group_id"`
	Body    GroupSettingsInputBody
}

type GroupSettingsOutput struct {
	Body GroupSettingsBody
}

func groupSettingsBody(s groups.Settings) GroupSettingsBody {
	kinds := s.DeleteServiceMessages
	if kinds == nil {
		kinds = []string{}
	}
	return GroupSettingsBody{DeleteServiceMessages: kinds, MuteChannelAsBan: s.MuteChannelAsBan}
}

type GroupBody struct {
	ID             int64              `json:"id"`
	ChatID         int64              `json:"chat_id"`
	Title          string             `json:"title"`
	Type           string             `json:"type" enum:"group,supergroup"`
	BotStatus      string             `json:"bot_status" enum:"present,left"`
	Serving        bool               `json:"serving"`
	AddedBy        *AddedBy           `json:"added_by" required:"false" doc:"null when unknown"`
	JoinedAt       time.Time          `json:"joined_at"`
	LeftAt         *time.Time         `json:"left_at" nullable:"true"`
	AdminsSyncedAt *time.Time         `json:"admins_synced_at" nullable:"true"`
	AdminsStale    bool               `json:"admins_stale"`
	AdminType      *string            `json:"admin_type" enum:"owner,admin" nullable:"true"`
	AllowedActions []string           `json:"allowed_actions"`
	Admins         []GroupAdminItem   `json:"admins"`
	Settings       GroupSettingsBody  `json:"settings"`
	RecordExports  GroupRecordExports `json:"record_exports"`

	NotServingReason *string             `json:"not_serving_reason" nullable:"true" doc:"null while serving; one of not_admitted, main_bot_absent, none_selected, unbound, instance_not_granted, bot_missing, bot_disabled, registrant_banned, token_invalid, occupied, bot_absent, not_allowed"`
	ServiceBot       GroupServiceBotBody `json:"service_bot"`
	SendNodes        GroupSendNodesBody  `json:"send_nodes"`
}

type GroupServiceBotBody struct {
	Kind       *string `json:"kind" nullable:"true" doc:"null when none is chosen or it was unbound; one of instance, user"`
	BotID      *int64  `json:"bot_id" nullable:"true"`
	Username   *string `json:"username" nullable:"true"`
	Implicit   bool    `json:"implicit" doc:"An allowlisted group that never chose one uses the instance bot"`
	Delegation bool    `json:"delegation" doc:"Admins may change the group service bot"`
}

type GroupSendNodesBody struct {
	Delegation bool `json:"delegation" doc:"Admins may configure send nodes"`
}

func serviceBotUsername(kind string, bot BotStatus) *string {
	if kind == store.ServiceBotKindInstance && bot.Username != "" {
		u := bot.Username
		return &u
	}
	return nil
}

func groupServiceBotUsername(kind string, userBot *string, bot BotStatus) *string {
	if kind == store.ServiceBotKindUser {
		return userBot
	}
	return serviceBotUsername(kind, bot)
}

func reasonPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

type GroupRecordExports struct {
	Available  bool `json:"available" doc:"The instance has a storage backend for record exports"`
	Delegation bool `json:"delegation" doc:"Admins may export records"`
}

type GroupPathInput struct {
	GroupID int64 `path:"group_id" doc:"Internal group ID; stays the same when a group is upgraded to a supergroup"`
}

type GroupOutput struct {
	Body GroupBody
}

type RefreshBody struct {
	Result            string    `json:"result" enum:"refreshed,cooldown,failed"`
	RetryAfterSeconds int       `json:"retry_after_seconds"`
	Group             GroupBody `json:"group"`
}

type RefreshOutput struct {
	Body RefreshBody
}

func groupBody(ctx context.Context, svc *groups.Service, rx *recordexports.Service, bot BotStatus, groupID int64, grant authz.Grant) (GroupBody, error) {
	d, err := svc.Detail(ctx, groupID)
	if err != nil {
		return GroupBody{}, err
	}
	caller, _ := Caller(ctx)
	g := d.Group
	b := GroupBody{
		ID: g.ID, ChatID: g.ChatID, Title: g.Title, Type: g.Type, BotStatus: g.BotStatus, Serving: d.Serving,
		AddedBy: addedBy(g.AddedByID, g.AddedByName), JoinedAt: g.JoinedAt, LeftAt: g.LeftAt,
		AdminsSyncedAt: g.AdminsSyncedAt, AdminsStale: grant.Stale,
		AllowedActions: authz.AllowedActions(caller, grant.AdminType, grant.Group),
		Admins:         make([]GroupAdminItem, 0, len(d.Admins)),
		Settings:       groupSettingsBody(groups.SettingsOf(&g)),
		RecordExports:  GroupRecordExports{Available: rx != nil && rx.Enabled(), Delegation: g.RecordExportDelegation},

		NotServingReason: reasonPtr(d.NotServingReason),
		ServiceBot: GroupServiceBotBody{BotID: d.ServiceBot.BotID, Username: groupServiceBotUsername(d.ServiceBot.Kind, d.ServiceBot.Username, bot),
			Implicit: d.ServiceBot.Implicit, Delegation: d.ServiceBot.Delegation},
		SendNodes: GroupSendNodesBody{Delegation: d.SendNodes.Delegation},
	}
	b.ServiceBot.Kind = reasonPtr(d.ServiceBot.Kind)
	if grant.AdminType != "" {
		t := grant.AdminType
		b.AdminType = &t
	}
	for _, a := range d.Admins {
		b.Admins = append(b.Admins, GroupAdminItem{TelegramID: a.TelegramID, DisplayName: a.DisplayName, AdminType: a.AdminType, Username: a.Username})
	}
	return b, nil
}

func RegisterGroups(api huma.API, svc *groups.Service, rx *recordexports.Service, bot BotStatus) {
	huma.Register(api, huma.Operation{
		OperationID: "listMyGroups",
		Method:      http.MethodGet,
		Path:        "/api/groups",
		Summary:     "List the groups the current user administers",
		Tags:        []string{"groups"},
		Security:    secured,
		Errors:      []int{http.StatusUnauthorized, http.StatusServiceUnavailable},
	}, func(ctx context.Context, _ *struct{}) (*MyGroupsOutput, error) {
		caller, _ := Caller(ctx)
		list, err := svc.ListMine(ctx, caller.TelegramID)
		if err != nil {
			return nil, mapErr(err)
		}
		out := &MyGroupsOutput{}
		out.Body.Items = make([]MyGroupItem, 0, len(list))
		for _, g := range list {
			out.Body.Items = append(out.Body.Items, MyGroupItem{ID: g.ID, ChatID: g.ChatID, Title: g.Title, Type: g.Type, AdminType: g.AdminType, Serving: g.Serving,
				BotStatus: g.BotStatus, LeftAt: g.LeftAt})
		}
		return out, nil
	})

	huma.Register(api, Action(huma.Operation{
		OperationID: "getGroup",
		Method:      http.MethodGet,
		Path:        "/api/groups/{group_id}",
		Summary:     "Get a group's home page data",
		Tags:        []string{"groups"},
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusServiceUnavailable},
	}, authz.ActionGroupView), func(ctx context.Context, in *GroupPathInput) (*GroupOutput, error) {
		grant, _ := Granted(ctx)
		b, err := groupBody(ctx, svc, rx, bot, in.GroupID, grant)
		if err != nil {
			return nil, mapErr(err)
		}
		return &GroupOutput{Body: b}, nil
	})

	huma.Register(api, Action(huma.Operation{
		OperationID: "setGroupSettings",
		Method:      http.MethodPut,
		Path:        "/api/groups/{group_id}/settings",
		Summary:     "Replace a group's settings",
		Tags:        []string{"groups"},
		Errors:      []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusServiceUnavailable},
		// huma's own enum check would answer an unknown kind at body.delete_service_messages[i] with its
		// own message; the contract wants body.delete_service_messages and unknown_value from groups.
		SkipValidateBody: true,
	}, authz.ActionGroupSettingsManage), func(ctx context.Context, in *SetGroupSettingsInput) (*GroupSettingsOutput, error) {
		if in.Body.DeleteServiceMessages == nil {
			return nil, invalidInput("body.delete_service_messages", "required")
		}
		if in.Body.MuteChannelAsBan == nil {
			return nil, invalidInput("body.mute_channel_as_ban", "required")
		}
		s, err := svc.SetSettings(ctx, grantedGroupID(ctx, in.GroupID), groups.Settings{
			DeleteServiceMessages: in.Body.DeleteServiceMessages, MuteChannelAsBan: *in.Body.MuteChannelAsBan,
		})
		if err != nil {
			return nil, mapErr(err)
		}
		return &GroupSettingsOutput{Body: groupSettingsBody(s)}, nil
	})

	huma.Register(api, Action(huma.Operation{
		OperationID: "refreshGroupInfo",
		Method:      http.MethodPost,
		Path:        "/api/groups/{group_id}/refresh",
		Summary:     "Refresh the group's title, type and admin list from Telegram",
		Tags:        []string{"groups"},
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusServiceUnavailable},
	}, authz.ActionGroupInfoRefresh), func(ctx context.Context, in *GroupPathInput) (*RefreshOutput, error) {
		grant, _ := Granted(ctx)
		g := grant.Group
		if g == nil {
			var err error
			if g, err = svc.Group(ctx, in.GroupID); err != nil {
				return nil, mapErr(err)
			}
		}
		res, err := svc.RefreshInfo(ctx, g)
		if err != nil {
			return nil, mapErr(err)
		}
		if res.Result == groups.RefreshDone {
			grant.Stale = false
		}
		b, err := groupBody(ctx, svc, rx, bot, in.GroupID, grant)
		if err != nil {
			return nil, mapErr(err)
		}
		if b.BotStatus != store.BotStatusPresent {
			b.AdminType = nil
		}
		return &RefreshOutput{Body: RefreshBody{
			Result: res.Result, RetryAfterSeconds: int(math.Ceil(res.RetryAfter.Seconds())), Group: b,
		}}, nil
	})
}
