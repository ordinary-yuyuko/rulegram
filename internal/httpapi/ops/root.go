package ops

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/access"
	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/retention"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type RootGroupItem struct {
	GroupLimitsBody

	ID           int64       `json:"id"`
	ChatID       int64       `json:"chat_id"`
	Title        string      `json:"title"`
	Type         string      `json:"type" enum:"group,supergroup"`
	BotStatus    string      `json:"bot_status" enum:"present,left"`
	Serving      bool        `json:"serving"`
	AddedBy      *AddedBy    `json:"added_by" required:"false" doc:"null when unknown"`
	JoinedAt     time.Time   `json:"joined_at"`
	LeftAt       *time.Time  `json:"left_at" nullable:"true"`
	GrantsCustom bool        `json:"grants_custom" doc:"The group has its own grant exceptions"`
	PurgeAt      *time.Time  `json:"purge_at,omitempty" required:"false" doc:"When the group's data will be deleted; may be in the past; absent unless the bot left and it is not purged yet"`
	PurgedAt     *time.Time  `json:"purged_at,omitempty" required:"false" doc:"When the group's data was deleted; absent unless the bot left and it was purged after leaving"`
	KV           RootGroupKV `json:"kv"`

	ServiceBot         RootServiceBot `json:"service_bot"`
	InstanceBotGranted bool           `json:"instance_bot_granted" doc:"Whether the group may use the instance bot, after Root's exception"`
}

type RootServiceBot struct {
	Kind     *string `json:"kind" nullable:"true" doc:"null when none is chosen or it was unbound; one of instance, user"`
	BotID    *int64  `json:"bot_id" nullable:"true"`
	Username *string `json:"username" nullable:"true"`
}

func rootServiceBot(kind string, botID *int64, userBot *string, bot BotStatus) RootServiceBot {
	if kind != store.ServiceBotKindInstance && kind != store.ServiceBotKindUser {
		return RootServiceBot{}
	}
	k := kind
	return RootServiceBot{Kind: &k, BotID: botID, Username: groupServiceBotUsername(kind, userBot, bot)}
}

func purgedAt(botStatus string, leftAt, purgedAt *time.Time) *time.Time {
	if botStatus != store.BotStatusLeft || purgedAt == nil || (leftAt != nil && purgedAt.Before(*leftAt)) {
		return nil
	}
	return purgedAt
}

type ListAllGroupsInput struct {
	PageInput

	Q         string `query:"q" doc:"Part of the group title, or a full chat ID"`
	BotStatus string `query:"bot_status" enum:"present,left"`
	Serving   string `query:"serving" enum:"true,false"`
}

type ListAllGroupsOutput struct {
	Body Page[RootGroupItem]
}

type idKey struct {
	ID int64 `json:"id"`
}

func RegisterRootGroups(api huma.API, svc *groups.Service, bps *blueprint.Service, ret *retention.Service, gkv *groupkv.Service, bot BotStatus) {
	huma.Register(api, Action(huma.Operation{
		OperationID: "listAllGroups",
		Method:      http.MethodGet,
		Path:        "/api/root/groups",
		Summary:     "List every registered group",
		Tags:        []string{"root"},
		Errors:      []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusNotFound, http.StatusServiceUnavailable},
	}, authz.ActionInstanceGroups), func(ctx context.Context, in *ListAllGroupsInput) (*ListAllGroupsOutput, error) {
		var after idKey
		if _, err := DecodeCursor(in.Cursor, &after); err != nil {
			return nil, err
		}
		f := groups.AllFilter{Q: in.Q, BotStatus: in.BotStatus}
		if in.Serving != "" {
			v := in.Serving == "true"
			f.Serving = &v
		}
		list, more, err := svc.ListAll(ctx, f, after.ID, in.Limit)
		if err != nil {
			return nil, mapErr(err)
		}
		ids := make([]int64, len(list))
		for i, g := range list {
			ids[i] = g.ID
		}
		limits, err := bps.GroupLimitsFor(ctx, ids)
		if err != nil {
			return nil, mapErr(err)
		}
		kvs, err := gkv.Overviews(ctx, ids)
		if err != nil {
			return nil, mapErr(err)
		}
		out := &ListAllGroupsOutput{}
		out.Body.Items = make([]RootGroupItem, 0, len(list))
		for _, g := range list {
			out.Body.Items = append(out.Body.Items, RootGroupItem{
				ID: g.ID, ChatID: g.ChatID, Title: g.Title, Type: g.Type, BotStatus: g.BotStatus, Serving: g.Serving,
				AddedBy: addedBy(g.AddedByID, g.AddedByName), JoinedAt: g.JoinedAt, LeftAt: g.LeftAt,
				GroupLimitsBody: groupLimits(limits[g.ID]),
				PurgeAt:         ret.PurgeAt(g.BotStatus, g.LeftAt, g.PurgedAt),
				PurgedAt:        purgedAt(g.BotStatus, g.LeftAt, g.PurgedAt),
				GrantsCustom: grants.Custom(&store.Group{GrantReferences: g.GrantReferences, GrantPublicPages: g.GrantPublicPages,
					GrantImages: g.GrantImages, GrantPersonalChannel: g.GrantPersonalChannel, GrantImageStorage: g.GrantImageStorage}),
				KV:                 rootGroupKV(kvs[g.ID]),
				ServiceBot:         rootServiceBot(g.ServiceBotKind, g.ServiceBotID, g.ServiceBotUsername, bot),
				InstanceBotGranted: g.InstanceBotGranted,
			})
		}
		if more {
			if out.Body.NextCursor, err = EncodeCursor(idKey{ID: list[len(list)-1].ID}); err != nil {
				return nil, mapErr(err)
			}
		}
		return out, nil
	})
}

type RootRef struct {
	TelegramID  int64   `json:"telegram_id"`
	DisplayName *string `json:"display_name" nullable:"true"`
}

type AccessModeBody struct {
	Mode      string    `json:"mode" enum:"open,allowlist"`
	UpdatedBy *RootRef  `json:"updated_by" required:"false" doc:"null when unknown"`
	UpdatedAt time.Time `json:"updated_at"`
}

type AccessModeOutput struct {
	Body AccessModeBody
}

type SetAccessModeInput struct {
	Body struct {
		Mode string `json:"mode" enum:"open,allowlist"`
	}
}

type PreviewAccessModeInput struct {
	Mode string `query:"mode" required:"true" enum:"open,allowlist"`
}

type PreviewAccessModeOutput struct {
	Body struct {
		AddedToAllowlist  int64 `json:"added_to_allowlist" doc:"Groups the bot is in that the switch would add to the allowlist"`
		InstanceBotGroups int64 `json:"instance_bot_groups" doc:"Groups that never chose a service bot and would start being served by the instance bot"`
	}
}

type SetAccessModeOutput struct {
	Body struct {
		Mode             string `json:"mode" enum:"open,allowlist"`
		AddedToAllowlist int    `json:"added_to_allowlist"`
	}
}

type AllowlistGroupRef struct {
	ID        int64  `json:"id"`
	BotStatus string `json:"bot_status" enum:"present,left"`
}

type AllowlistItem struct {
	ChatID    int64              `json:"chat_id"`
	Title     *string            `json:"title" nullable:"true"`
	Source    string             `json:"source" enum:"approved,manual,mode_switch"`
	CreatedBy RootRef            `json:"created_by"`
	CreatedAt time.Time          `json:"created_at"`
	Group     *AllowlistGroupRef `json:"group" required:"false" doc:"null when unknown"`
}

type ListAllowlistOutput struct {
	Body Page[AllowlistItem]
}

type AddAllowlistInput struct {
	Body struct {
		ChatID int64 `json:"chat_id" maximum:"-1" doc:"Telegram chat ID of the group (negative)"`
	}
}

type AllowlistItemOutput struct {
	Body AllowlistItem
}

type ChatPathInput struct {
	ChatID int64 `path:"chat_id" doc:"Telegram chat ID of the group"`
}

type AdmissionRequestItem struct {
	ChatID      int64     `json:"chat_id"`
	Title       string    `json:"title"`
	AddedBy     *AddedBy  `json:"added_by" required:"false" doc:"null when unknown"`
	FirstSeenAt time.Time `json:"first_seen_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
	Count       int       `json:"count"`
	Status      string    `json:"status" enum:"pending,rejected"`
}

type ListRequestsInput struct {
	PageInput

	Status string `query:"status" enum:"pending,rejected" required:"true"`
}

type ListRequestsOutput struct {
	Body Page[AdmissionRequestItem]
}

func allowlistItem(e access.AllowlistItem) AllowlistItem {
	it := AllowlistItem{
		ChatID: e.ChatID, Title: e.Title, Source: e.Source, CreatedAt: e.CreatedAt,
		CreatedBy: RootRef{TelegramID: e.CreatedBy, DisplayName: e.CreatorName},
	}
	if e.GroupID != nil && e.GroupBotStatus != nil {
		it.Group = &AllowlistGroupRef{ID: *e.GroupID, BotStatus: *e.GroupBotStatus}
	}
	return it
}

func RegisterRootAccess(api huma.API, svc *access.Service) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable}
	op := func(id, method, path, summary string, status int) huma.Operation {
		return Action(huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary,
			Tags: []string{"root"}, Errors: errs, DefaultStatus: status,
		}, authz.ActionInstanceAccessMgr)
	}
	root := func(ctx context.Context) int64 {
		c, _ := Caller(ctx)
		return c.TelegramID
	}

	huma.Register(api, op("getAccessMode", http.MethodGet, "/api/root/access-mode", "Get the instance access mode", 0),
		func(ctx context.Context, _ *struct{}) (*AccessModeOutput, error) {
			st, err := svc.Mode(ctx)
			if err != nil {
				return nil, mapErr(err)
			}
			out := &AccessModeOutput{Body: AccessModeBody{Mode: st.Value, UpdatedAt: st.UpdatedAt}}
			if st.UpdatedBy != nil {
				out.Body.UpdatedBy = &RootRef{TelegramID: *st.UpdatedBy, DisplayName: svc.DisplayName(ctx, *st.UpdatedBy)}
			}
			return out, nil
		})

	huma.Register(api, op("setAccessMode", http.MethodPut, "/api/root/access-mode", "Set the instance access mode", 0),
		func(ctx context.Context, in *SetAccessModeInput) (*SetAccessModeOutput, error) {
			n, err := svc.SetMode(ctx, in.Body.Mode, root(ctx))
			if err != nil {
				return nil, mapErr(err)
			}
			out := &SetAccessModeOutput{}
			out.Body.Mode, out.Body.AddedToAllowlist = in.Body.Mode, n
			return out, nil
		})

	huma.Register(api, op("previewAccessMode", http.MethodGet, "/api/root/access-mode/preview", "Preview what switching the access mode would change", 0),
		func(ctx context.Context, in *PreviewAccessModeInput) (*PreviewAccessModeOutput, error) {
			p, err := svc.PreviewMode(ctx, in.Mode)
			if err != nil {
				return nil, mapErr(err)
			}
			out := &PreviewAccessModeOutput{}
			out.Body.AddedToAllowlist, out.Body.InstanceBotGroups = p.AddedToAllowlist, p.InstanceBotGroups
			return out, nil
		})

	huma.Register(api, op("listAllowlist", http.MethodGet, "/api/root/allowlist", "List the group allowlist", 0),
		func(ctx context.Context, in *PageInput) (*ListAllowlistOutput, error) {
			var after access.TimeKey
			has, err := DecodeCursor(in.Cursor, &after)
			if err != nil {
				return nil, err
			}
			var ap *access.TimeKey
			if has {
				ap = &after
			}
			list, more, err := svc.ListAllowlist(ctx, ap, in.Limit)
			if err != nil {
				return nil, mapErr(err)
			}
			out := &ListAllowlistOutput{}
			out.Body.Items = make([]AllowlistItem, 0, len(list))
			for _, e := range list {
				out.Body.Items = append(out.Body.Items, allowlistItem(e))
			}
			if more {
				last := list[len(list)-1]
				if out.Body.NextCursor, err = EncodeCursor(access.TimeKey{At: last.CreatedAt, ChatID: last.ChatID}); err != nil {
					return nil, mapErr(err)
				}
			}
			return out, nil
		})

	huma.Register(api, op("addAllowlistEntry", http.MethodPost, "/api/root/allowlist", "Add a group to the allowlist by chat ID", http.StatusCreated),
		func(ctx context.Context, in *AddAllowlistInput) (*AllowlistItemOutput, error) {
			if err := svc.AddAllowlist(ctx, in.Body.ChatID, root(ctx)); err != nil {
				return nil, mapErr(err)
			}
			e, err := svc.AllowlistItem(ctx, in.Body.ChatID)
			if err != nil {
				return nil, mapErr(err)
			}
			return &AllowlistItemOutput{Body: allowlistItem(e)}, nil
		})

	huma.Register(api, op("removeAllowlistEntry", http.MethodDelete, "/api/root/allowlist/{chat_id}", "Remove a group from the allowlist", http.StatusNoContent),
		func(ctx context.Context, in *ChatPathInput) (*struct{}, error) {
			return nil, mapErr(svc.RemoveAllowlist(ctx, in.ChatID, root(ctx)))
		})

	huma.Register(api, op("listAdmissionRequests", http.MethodGet, "/api/root/admission-requests", "List admission requests", 0),
		func(ctx context.Context, in *ListRequestsInput) (*ListRequestsOutput, error) {
			var after access.TimeKey
			has, err := DecodeCursor(in.Cursor, &after)
			if err != nil {
				return nil, err
			}
			var ap *access.TimeKey
			if has {
				ap = &after
			}
			list, more, err := svc.ListRequests(ctx, in.Status, ap, in.Limit)
			if err != nil {
				return nil, mapErr(err)
			}
			out := &ListRequestsOutput{}
			out.Body.Items = make([]AdmissionRequestItem, 0, len(list))
			for _, r := range list {
				out.Body.Items = append(out.Body.Items, requestItem(r))
			}
			if more {
				last := list[len(list)-1]
				if out.Body.NextCursor, err = EncodeCursor(access.TimeKey{At: last.LastSeenAt, ChatID: last.ChatID}); err != nil {
					return nil, mapErr(err)
				}
			}
			return out, nil
		})

	huma.Register(api, op("approveAdmissionRequest", http.MethodPost, "/api/root/admission-requests/{chat_id}/approve", "Approve an admission request", 0),
		func(ctx context.Context, in *ChatPathInput) (*AllowlistItemOutput, error) {
			if err := svc.Approve(ctx, in.ChatID, root(ctx)); err != nil {
				return nil, mapErr(err)
			}
			e, err := svc.AllowlistItem(ctx, in.ChatID)
			if err != nil {
				return nil, mapErr(err)
			}
			return &AllowlistItemOutput{Body: allowlistItem(e)}, nil
		})

	huma.Register(api, op("rejectAdmissionRequest", http.MethodPost, "/api/root/admission-requests/{chat_id}/reject", "Reject an admission request", http.StatusNoContent),
		func(ctx context.Context, in *ChatPathInput) (*struct{}, error) {
			return nil, mapErr(svc.Reject(ctx, in.ChatID, root(ctx)))
		})

	huma.Register(api, op("restoreAdmissionRequest", http.MethodPost, "/api/root/admission-requests/{chat_id}/restore", "Undo the rejection of an admission request", http.StatusNoContent),
		func(ctx context.Context, in *ChatPathInput) (*struct{}, error) {
			return nil, mapErr(svc.Restore(ctx, in.ChatID, root(ctx)))
		})
}

func requestItem(r store.AdmissionRequest) AdmissionRequestItem {
	return AdmissionRequestItem{
		ChatID: r.ChatID, Title: r.Title, AddedBy: addedBy(r.AddedByID, r.AddedByName),
		FirstSeenAt: r.FirstSeenAt, LastSeenAt: r.LastSeenAt, Count: r.Count, Status: r.Status,
	}
}

func rootGroupKV(o groupkv.Overview) RootGroupKV {
	return RootGroupKV{Used: o.Used, Limit: o.Limit, Busy24h: o.Busy24h, Disabled: o.Disabled}
}
