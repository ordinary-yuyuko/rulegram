//go:build integration

package app_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

func (e *ubE2E) grant(t *testing.T, botID, gid int64) *store.UserBotGrant {
	t.Helper()
	g, err := store.GetUserBotGrant(context.Background(), e.DB, botID, gid)
	if err != nil {
		t.Fatalf("grant %d/%d: %v", botID, gid, err)
	}
	return g
}

func (e *ubE2E) refreshAdmins(t *testing.T, c *http.Client, gid int64) {
	t.Helper()
	e.call(t, c, http.MethodPost, "/api/groups/"+gcIDs(gid)+"/refresh", nil).want(t, "refreshGroupInfo", http.StatusOK)
}

func TestGSBUS4GrantFollowsAdminship(t *testing.T) {
	e := ubStart(t, testutil.AppOptions{TuneGroups: func(o *groups.Options) { o.ManualCooldown = time.Millisecond }})
	const owner, reg, chat = int64(2600), int64(2601), int64(-1002601)
	regc := browserFor(t, e.AppEnv, reg)
	ownc := browserFor(t, e.AppEnv, owner)
	g := gsbJoin(t, e.AppEnv, chat, owner, reg)
	tok := e.register(t, reg, 7601)
	e.join(tok, chat, owner)
	eventually(t, "default grant on", func() bool {
		gr, err := store.GetUserBotGrant(context.Background(), e.DB, 7601, g.ID)
		return err == nil && gr.Allowed && gr.OwnerWasAdmin
	})
	e.bind(t, g.ID, 7601)

	e.TG.SetBotStatusFor(tok, chat, owner, models.ChatMemberTypeLeft, true)
	e.join(tok, chat, owner)
	gsbSettle(t, e.AppEnv)
	if gr := e.grant(t, 7601, g.ID); !gr.Allowed {
		t.Fatal("leaving and rejoining reset the grant")
	}

	e.TG.SetMemberStatusSilently(chat, reg, models.ChatMemberTypeMember)
	e.refreshAdmins(t, ownc, g.ID)
	eventually(t, "lost_admin turns the grant off and unbinds", func() bool {
		gr := e.grant(t, 7601, g.ID)
		row := e.group(t, g.ID)
		return !gr.Allowed && gsbStr(gr.AutoOffReason) == "lost_admin" &&
			row.ServiceBotKind == store.ServiceBotKindNone && gsbStr(row.UnboundReason) == "lost_admin"
	})
	var reason string
	for _, c := range e.myBot(t, regc, 7601).Chats {
		if c.ChatID == chat {
			reason = gsbStr(c.AutoOffReason)
		}
	}
	if reason != "lost_admin" {
		t.Fatalf("my bot shows reason %q", reason)
	}

	e.setGrant(t, regc, 7601, g.ID, true).want(t, "setMyBotGrant on", http.StatusNoContent)
	e.refreshAdmins(t, ownc, g.ID)
	if gr := e.grant(t, 7601, g.ID); !gr.Allowed {
		t.Fatal("a refresh turned a hand-set grant off again")
	}

	e.bind(t, g.ID, 7601)
	e.setGrant(t, regc, 7601, g.ID, false).want(t, "setMyBotGrant off", http.StatusNoContent)
	if row := e.group(t, g.ID); row.ServiceBotKind != store.ServiceBotKindNone || gsbStr(row.UnboundReason) != "grant_off" {
		t.Fatalf("grant off kept the binding: %+v", row)
	}
}

func TestGSBUS4OthersBotsAndDelete(t *testing.T) {
	e := ubStart(t, testutil.AppOptions{})
	const reg, other, chat = int64(2701), int64(2702), int64(-1002701)
	regc := browserFor(t, e.AppEnv, reg)
	otherc := browserFor(t, e.AppEnv, other)
	g := gsbJoin(t, e.AppEnv, chat, reg)
	tok := e.register(t, reg, 7701)
	e.join(tok, chat, reg)
	eventually(t, "grant", func() bool {
		_, err := store.GetUserBotGrant(context.Background(), e.DB, 7701, g.ID)
		return err == nil
	})
	e.bind(t, g.ID, 7701)

	for _, c := range []*http.Client{otherc, e.root} {
		e.call(t, c, http.MethodGet, "/api/my/bots/7701", nil).want(t, "getMyBot of another", http.StatusNotFound)
		e.setGrant(t, c, 7701, g.ID, false).want(t, "setMyBotGrant of another", http.StatusNotFound)
		e.call(t, c, http.MethodDelete, "/api/my/bots/7701", nil).want(t, "deleteMyBot of another", http.StatusNotFound)
	}
	if row := e.group(t, g.ID); row.ServiceBotKind != store.ServiceBotKindUser {
		t.Fatal("someone else's request unbound the bot")
	}

	r := e.call(t, regc, http.MethodGet, "/api/my/bots/7701/impact", nil)
	r.want(t, "getMyBotImpact", http.StatusOK)
	var impact struct {
		Groups []struct {
			GroupID int64 `json:"group_id"`
		} `json:"groups"`
	}
	mustJSON(t, r.body, &impact)
	if len(impact.Groups) != 1 || impact.Groups[0].GroupID != g.ID {
		t.Fatalf("impact %s", r.body)
	}
	e.call(t, regc, http.MethodDelete, "/api/my/bots/7701", nil).want(t, "deleteMyBot", http.StatusNoContent)
	e.noBot(t, 7701)
	if row := e.group(t, g.ID); row.ServiceBotKind != store.ServiceBotKindNone || gsbStr(row.UnboundReason) != "deleted" {
		t.Fatalf("group after delete: %+v", row)
	}
	eventually(t, "polling stopped", func() bool { return e.TG.ActivePolls(tok) == 0 })
	n := len(e.TG.CallsFor(tok, "getUpdates"))
	gsbSettle(t, e.AppEnv)
	if m := len(e.TG.CallsFor(tok, "getUpdates")); m > n {
		t.Fatalf("deleted bot kept polling: %d → %d", n, m)
	}
	e.call(t, regc, http.MethodGet, "/api/my/bots/"+strconv.FormatInt(7701, 10), nil).want(t, "getMyBot after delete", http.StatusNotFound)
}

func TestGSBUS4SelectThroughAPI(t *testing.T) {
	const chat, x = int64(-1003901), int64(7901)
	e, ub := gsbPipeline(t, chat, nil)
	tok := ub.register(t, groupAdminID, x)
	gsbJoinBot(t, e, ub, tok, x, chat, e.gid, groupOwnerID)
	if gr := ub.grant(t, x, e.gid); !gr.Allowed {
		t.Fatal("registrant is a group admin but the grant is off")
	}
	gsbSelectUser(t, e, e.admin, e.gid, x).want(t, "admin selects without delegation", http.StatusForbidden)
	if row := ub.group(t, e.gid); row.ServiceBotKind == store.ServiceBotKindUser {
		t.Fatalf("admin bound the bot: %+v", row)
	}
	gsbSelectUser(t, e, e.owner, e.gid, x).want(t, "owner selects", http.StatusOK)
	ub.waitServing(t, e.owner, e.gid, true, "")

	ub.setGrant(t, e.admin, x, e.gid, false).want(t, "registrant turns the grant off", http.StatusNoContent)
	if row := ub.group(t, e.gid); row.ServiceBotKind != store.ServiceBotKindNone || gsbStr(row.UnboundReason) != "grant_off" {
		t.Fatalf("grant off kept the binding: %+v", row)
	}
	ub.waitServing(t, e.owner, e.gid, false, "unbound")
	gsbSelectUser(t, e, e.owner, e.gid, x).wantReason(t, "select after grant off", http.StatusConflict, "not_allowed")
}
