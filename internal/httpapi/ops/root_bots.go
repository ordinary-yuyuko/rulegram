package ops

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/userbots"
)

type InstanceBotGrantBody struct {
	Exception *bool `json:"exception" nullable:"true" doc:"null follows the access mode"`
	Default   bool  `json:"default" doc:"What the access mode allows: yes in allowlist mode, no in open mode"`
	Effective bool  `json:"effective"`
}

type InstanceBotGrantOutput struct{ Body InstanceBotGrantBody }

type SetInstanceBotGrantInput struct {
	GroupID int64 `path:"group_id"`
	Body    struct {
		Exception *bool `json:"exception" required:"true" nullable:"true" doc:"null follows the access mode"`
	}
}

type BotOwnerBody struct {
	TelegramID  int64   `json:"telegram_id"`
	DisplayName *string `json:"display_name" nullable:"true"`
}

type RootUserBotItem struct {
	BotID            int64        `json:"bot_id"`
	Username         string       `json:"username"`
	Name             string       `json:"name"`
	Owner            BotOwnerBody `json:"owner"`
	State            string       `json:"state" enum:"ok,token_invalid,occupied,disabled"`
	Disabled         bool         `json:"disabled"`
	ReadsAllMessages bool         `json:"reads_all_messages"`
	RegisteredAt     time.Time    `json:"registered_at"`
	IdleSince        *time.Time   `json:"idle_since" nullable:"true"`
	LastUpdateAt     *time.Time   `json:"last_update_at" nullable:"true"`
	Groups           []MyBotGroup `json:"groups"`
}

type ListUserBotsInput struct {
	PageNumberInput

	Q     string `query:"q"`
	State string `query:"state" enum:"ok,token_invalid,occupied,disabled,"`
}

type ListUserBotsOutput struct {
	Body struct {
		Items      []RootUserBotItem `json:"items"`
		Total      int               `json:"total"`
		LimitTotal int               `json:"limit_total"`
	}
}

type BotLeaderOutput struct {
	Body struct {
		Held  bool       `json:"held"`
		ID    *string    `json:"id" nullable:"true"`
		Host  *string    `json:"host" nullable:"true"`
		Since *time.Time `json:"since" nullable:"true"`
	}
}

type SetUserBotDisabledInput struct {
	BotID int64 `path:"bot_id"`
	Body  struct {
		Disabled bool `json:"disabled"`
	}
}

type UserBotDisabledOutput struct {
	Body struct {
		Disabled bool `json:"disabled"`
	}
}

type BotRegistrantBody struct {
	TelegramID      int64       `json:"telegram_id"`
	DisplayName     *string     `json:"display_name" nullable:"true"`
	Banned          bool        `json:"banned"`
	BotLimit        *int        `json:"bot_limit" nullable:"true" doc:"null uses the instance default"`
	Bots            []MyBotItem `json:"bots"`
	RegisteredToday int         `json:"registered_today"`
}

type BotRegistrantOutput struct{ Body BotRegistrantBody }

type RegistrantPathInput struct {
	TgID int64 `path:"tg_id"`
}

type SetBotRegistrantInput struct {
	TgID int64 `path:"tg_id"`
	Body struct {
		Banned   bool `json:"banned"`
		BotLimit *int `json:"bot_limit" required:"true" nullable:"true" doc:"null uses the instance default"`
	}
}

type BotSettingsBody struct {
	RegisterPerMinute int `json:"register_per_minute" doc:"1 to 60"`
	RegisterPerDay    int `json:"register_per_day" doc:"1 to 1000"`
	TotalLimit        int `json:"total_limit" doc:"1 to 500"`
	PerUserLimit      int `json:"per_user_limit" doc:"1 to 100"`
	RecycleDays       int `json:"recycle_days" doc:"7 to 365, or 0 to never recycle"`
}

type BotSettingsOutput struct{ Body BotSettingsBody }
type SetBotSettingsInput struct{ Body BotSettingsBody }

func RegisterRootBots(api huma.API, ubs *userbots.Service) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusServiceUnavailable}
	op := func(id, method, path, summary string, more ...int) huma.Operation {
		return Action(huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary,
			Tags: []string{"root"}, Errors: append(append([]int{}, errs...), more...),
		}, authz.ActionInstanceBots)
	}
	get := func(ctx context.Context, groupID int64) (*InstanceBotGrantOutput, error) {
		g, err := ubs.InstanceGrant(ctx, groupID)
		if err != nil {
			return nil, mapErr(err)
		}
		return &InstanceBotGrantOutput{Body: InstanceBotGrantBody{Exception: g.Exception, Default: g.Default, Effective: g.Effective}}, nil
	}

	huma.Register(api, op("getInstanceBotGrant", http.MethodGet, "/api/root/groups/{group_id}/instance-bot-grant", "Get whether a group may use the instance bot"),
		func(ctx context.Context, in *GroupGrantsPathInput) (*InstanceBotGrantOutput, error) {
			return get(ctx, in.GroupID)
		})

	huma.Register(api, op("setInstanceBotGrant", http.MethodPut, "/api/root/groups/{group_id}/instance-bot-grant", "Set Root's exception for a group's use of the instance bot"),
		func(ctx context.Context, in *SetInstanceBotGrantInput) (*InstanceBotGrantOutput, error) {
			if err := ubs.SetInstanceGrant(ctx, in.GroupID, in.Body.Exception); err != nil {
				return nil, mapErr(err)
			}
			return get(ctx, in.GroupID)
		})

	huma.Register(api, op("listUserBots", http.MethodGet, "/api/root/bots", "List every registered user bot"),
		func(ctx context.Context, in *ListUserBotsInput) (*ListUserBotsOutput, error) {
			items, total, err := ubs.RootBots(ctx, userbots.RootBotFilter{Q: in.Q, State: in.State}, in.Page, in.Limit)
			if err != nil {
				return nil, mapErr(err)
			}
			st, err := ubs.Settings(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			out := &ListUserBotsOutput{}
			out.Body.Total, out.Body.LimitTotal = total, st.TotalLimit
			out.Body.Items = make([]RootUserBotItem, 0, len(items))
			for _, it := range items {
				out.Body.Items = append(out.Body.Items, RootUserBotItem{BotID: it.BotID, Username: it.Username, Name: it.Name,
					Owner: BotOwnerBody{TelegramID: it.Owner.TelegramID, DisplayName: it.Owner.DisplayName}, State: it.State, Disabled: it.Disabled,
					ReadsAllMessages: it.ReadsAllMessages, RegisteredAt: it.RegisteredAt, IdleSince: it.IdleSince, LastUpdateAt: it.LastUpdateAt,
					Groups: groupRefs(it.Groups)})
			}
			return out, nil
		})

	huma.Register(api, op("getBotLeader", http.MethodGet, "/api/root/bots/leader", "Show which process holds the bot lease"),
		func(ctx context.Context, _ *struct{}) (*BotLeaderOutput, error) {
			l, err := ubs.Leader(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			out := &BotLeaderOutput{}
			out.Body.Held = l.Held
			if l.Held {
				out.Body.ID, out.Body.Host, out.Body.Since = &l.ID, &l.Host, &l.Since
			}
			return out, nil
		})

	huma.Register(api, op("setUserBotDisabled", http.MethodPut, "/api/root/bots/{bot_id}/disabled", "Disable or re-enable a user bot"),
		func(ctx context.Context, in *SetUserBotDisabledInput) (*UserBotDisabledOutput, error) {
			c, _ := Caller(ctx)
			if err := ubs.SetDisabled(ctx, in.BotID, c.TelegramID, in.Body.Disabled); err != nil {
				return nil, mapErr(err)
			}
			out := &UserBotDisabledOutput{}
			out.Body.Disabled = in.Body.Disabled
			return out, nil
		})

	registrant := func(ctx context.Context, tgID int64) (*BotRegistrantOutput, error) {
		v, err := ubs.Registrant(ctx, tgID)
		if err != nil {
			return nil, mapErr(err)
		}
		b := BotRegistrantBody{TelegramID: v.TelegramID, DisplayName: v.DisplayName, Banned: v.Banned, BotLimit: v.BotLimit,
			Bots: make([]MyBotItem, 0, len(v.Bots)), RegisteredToday: v.RegisteredToday}
		for _, it := range v.Bots {
			b.Bots = append(b.Bots, myBotItem(it))
		}
		return &BotRegistrantOutput{Body: b}, nil
	}

	huma.Register(api, op("getBotRegistrant", http.MethodGet, "/api/root/bot-registrants/{tg_id}", "Get a registrant's bots, ban and limit"),
		func(ctx context.Context, in *RegistrantPathInput) (*BotRegistrantOutput, error) {
			return registrant(ctx, in.TgID)
		})

	huma.Register(api, op("setBotRegistrant", http.MethodPut, "/api/root/bot-registrants/{tg_id}", "Ban a registrant or set their bot limit", http.StatusConflict),
		func(ctx context.Context, in *SetBotRegistrantInput) (*BotRegistrantOutput, error) {
			c, _ := Caller(ctx)
			cur, err := ubs.Registrant(ctx, in.TgID)
			if err != nil {
				return nil, mapErr(err)
			}
			if !sameLimit(cur.BotLimit, in.Body.BotLimit) {
				if err := ubs.SetBotLimit(ctx, in.TgID, in.Body.BotLimit); err != nil {
					return nil, mapErr(err)
				}
			}
			if cur.Banned != in.Body.Banned {
				if err := ubs.SetBanned(ctx, in.TgID, c.TelegramID, in.Body.Banned); err != nil {
					return nil, mapErr(err)
				}
			}
			return registrant(ctx, in.TgID)
		})

	settings := func(st userbots.Settings) *BotSettingsOutput {
		return &BotSettingsOutput{Body: BotSettingsBody{RegisterPerMinute: st.RegisterPerMinute, RegisterPerDay: st.RegisterPerDay,
			TotalLimit: st.TotalLimit, PerUserLimit: st.PerUserLimit, RecycleDays: st.RecycleDays}}
	}

	huma.Register(api, op("getBotSettings", http.MethodGet, "/api/root/bot-settings", "Get the user bot limits"),
		func(ctx context.Context, _ *struct{}) (*BotSettingsOutput, error) {
			st, err := ubs.Settings(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			return settings(st), nil
		})

	huma.Register(api, op("setBotSettings", http.MethodPut, "/api/root/bot-settings", "Replace the user bot limits"),
		func(ctx context.Context, in *SetBotSettingsInput) (*BotSettingsOutput, error) {
			c, _ := Caller(ctx)
			b := in.Body
			st := userbots.Settings{RegisterPerMinute: b.RegisterPerMinute, RegisterPerDay: b.RegisterPerDay, TotalLimit: b.TotalLimit,
				PerUserLimit: b.PerUserLimit, RecycleDays: b.RecycleDays}
			if err := ubs.SetSettings(ctx, c.TelegramID, st); err != nil {
				return nil, mapErr(err)
			}
			st, err := ubs.Settings(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			return settings(st), nil
		})
}

func sameLimit(a, b *int) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}
