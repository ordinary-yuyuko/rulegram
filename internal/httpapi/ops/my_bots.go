package ops

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/userbots"
)

type MyBotItem struct {
	BotID            int64      `json:"bot_id"`
	Username         string     `json:"username"`
	Name             string     `json:"name"`
	State            string     `json:"state" enum:"ok,token_invalid,occupied,disabled"`
	ReadsAllMessages bool       `json:"reads_all_messages"`
	RegisteredAt     time.Time  `json:"registered_at"`
	GroupsInUse      int        `json:"groups_in_use"`
	IdleSince        *time.Time `json:"idle_since" nullable:"true"`
}

type MyBotsBody struct {
	Items          []MyBotItem `json:"items"`
	Used           int         `json:"used"`
	Limit          int         `json:"limit" doc:"-1 is no limit"`
	CanRegister    bool        `json:"can_register"`
	CannotRegister *string     `json:"cannot_register" nullable:"true" doc:"bots_only, banned or at_limit; null when can_register"`
	AddLink        string      `json:"add_link"`
}

type MyBotChat struct {
	ChatID        int64   `json:"chat_id"`
	Title         string  `json:"title"`
	GroupID       *int64  `json:"group_id" nullable:"true"`
	Status        string  `json:"status" enum:"present,left"`
	IsAdmin       bool    `json:"is_admin"`
	MyAdminType   *string `json:"my_admin_type" nullable:"true" doc:"owner or admin; null when neither"`
	InUse         bool    `json:"in_use"`
	Allowed       bool    `json:"allowed"`
	AutoOffReason *string `json:"auto_off_reason" nullable:"true"`
	Unavailable   *string `json:"unavailable" nullable:"true" doc:"main_bot_absent or admins_unknown"`
}

type MyBotDetail struct {
	MyBotItem

	Chats []MyBotChat `json:"chats"`
}

type MyBotGroup struct {
	GroupID int64  `json:"group_id"`
	Title   string `json:"title"`
}

type MyBotsOutput struct{ Body MyBotsBody }
type MyBotOutput struct{ Body MyBotDetail }
type MyBotImpactOutput struct {
	Body struct {
		Groups []MyBotGroup `json:"groups"`
	}
}

type MyBotPathInput struct {
	BotID int64 `path:"bot_id"`
}

type SetMyBotGrantInput struct {
	BotID int64 `path:"bot_id"`
	Body  struct {
		GroupID int64 `json:"group_id"`
		Allowed bool  `json:"allowed"`
	}
}

type UnbindMyBotInput struct {
	BotID int64 `path:"bot_id"`
	Body  struct {
		GroupID int64 `json:"group_id"`
	}
}

func myBotItem(b userbots.BotItem) MyBotItem {
	return MyBotItem{BotID: b.BotID, Username: b.Username, Name: b.Name, State: b.State, ReadsAllMessages: b.ReadsAllMessages,
		RegisteredAt: b.RegisteredAt, GroupsInUse: b.GroupsInUse, IdleSince: b.IdleSince}
}

func optString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func groupRefs(gs []userbots.GroupRef) []MyBotGroup {
	out := make([]MyBotGroup, 0, len(gs))
	for _, g := range gs {
		out = append(out, MyBotGroup{GroupID: g.ID, Title: g.Title})
	}
	return out
}

func RegisterMyBots(api huma.API, ubs *userbots.Service, bot BotStatus) {
	errs := []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusServiceUnavailable}
	op := func(id, method, path, summary string, more ...int) huma.Operation {
		return BotsScope(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary,
			Tags: []string{"my bots"}, Errors: append(append([]int{}, errs...), more...)})
	}
	caller := func(ctx context.Context) int64 {
		c, _ := Caller(ctx)
		return c.TelegramID
	}

	huma.Register(api, op("listMyBots", http.MethodGet, "/api/my/bots", "List the bots the current user registered"),
		func(ctx context.Context, _ *struct{}) (*MyBotsOutput, error) {
			l, err := ubs.MyBots(ctx, caller(ctx))
			if err != nil {
				return nil, mapErr(err)
			}
			b := MyBotsBody{Items: make([]MyBotItem, 0, len(l.Items)), Used: l.Used, Limit: l.Limit, CanRegister: l.CanRegister,
				CannotRegister: optString(l.CannotRegister), AddLink: "https://t.me/" + bot.Username}
			for _, it := range l.Items {
				b.Items = append(b.Items, myBotItem(it))
			}
			return &MyBotsOutput{Body: b}, nil
		})

	huma.Register(api, op("getMyBot", http.MethodGet, "/api/my/bots/{bot_id}", "Get one of the current user's bots with its chats"),
		func(ctx context.Context, in *MyBotPathInput) (*MyBotOutput, error) {
			d, err := ubs.MyBot(ctx, caller(ctx), in.BotID)
			if err != nil {
				return nil, mapErr(err)
			}
			b := MyBotDetail{MyBotItem: myBotItem(d.BotItem), Chats: make([]MyBotChat, 0, len(d.Chats))}
			for _, c := range d.Chats {
				b.Chats = append(b.Chats, MyBotChat{ChatID: c.ChatID, Title: c.Title, GroupID: c.GroupID, Status: c.Status, IsAdmin: c.IsAdmin,
					MyAdminType: c.MyAdminType, InUse: c.InUse, Allowed: c.Allowed, AutoOffReason: c.AutoOffReason, Unavailable: optString(c.Unavailable)})
			}
			return &MyBotOutput{Body: b}, nil
		})

	huma.Register(api, op("getMyBotImpact", http.MethodGet, "/api/my/bots/{bot_id}/impact", "List the groups that would lose this bot if it were deleted"),
		func(ctx context.Context, in *MyBotPathInput) (*MyBotImpactOutput, error) {
			gs, err := ubs.Impact(ctx, caller(ctx), in.BotID)
			if err != nil {
				return nil, mapErr(err)
			}
			out := &MyBotImpactOutput{}
			out.Body.Groups = groupRefs(gs)
			return out, nil
		})

	huma.Register(api, op("deleteMyBot", http.MethodDelete, "/api/my/bots/{bot_id}", "Delete a bot: unbind it everywhere, stop it and destroy its token"),
		func(ctx context.Context, in *MyBotPathInput) (*struct{}, error) {
			return nil, mapErr(ubs.DeleteBot(ctx, in.BotID, caller(ctx)))
		})

	huma.Register(api, op("setMyBotGrant", http.MethodPut, "/api/my/bots/{bot_id}/grant", "Allow or stop a group's use of this bot", http.StatusConflict, http.StatusUnprocessableEntity),
		func(ctx context.Context, in *SetMyBotGrantInput) (*struct{}, error) {
			return nil, mapErr(ubs.SetGrant(ctx, in.BotID, in.Body.GroupID, caller(ctx), in.Body.Allowed))
		})

	huma.Register(api, op("unbindMyBot", http.MethodPost, "/api/my/bots/{bot_id}/unbind", "Stop this bot serving a group", http.StatusConflict),
		func(ctx context.Context, in *UnbindMyBotInput) (*struct{}, error) {
			return nil, mapErr(ubs.UnbindMine(ctx, in.BotID, in.Body.GroupID, caller(ctx)))
		})

	huma.Register(api, op("retryMyBot", http.MethodPost, "/api/my/bots/{bot_id}/retry", "Try an occupied bot again now", http.StatusConflict, http.StatusTooManyRequests),
		func(ctx context.Context, in *MyBotPathInput) (*struct{}, error) {
			return nil, mapErr(ubs.Retry(ctx, in.BotID, caller(ctx)))
		})
}
