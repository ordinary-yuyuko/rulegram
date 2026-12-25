package actions_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

func (e *env) assertUntouched(t *testing.T) {
	t.Helper()
	if len(e.tg.calls) != 0 || len(e.tg.sent) != 0 {
		t.Fatalf("telegram calls %v", e.tg.calls)
	}
	if ls := e.logs(t); len(ls) != 0 {
		t.Fatalf("%d action logs", len(ls))
	}
	if len(e.q.tasks) != 0 {
		t.Fatalf("queued %v", e.q.tasks)
	}
}

func TestPlan(t *testing.T) {
	ctx := context.Background()
	user := &actions.Target{ID: 201, Name: "张三"}
	channel := &actions.Target{ID: -1009, Name: "频道", IsChannel: true}
	msg := &actions.Message{Text: "hi", ReplyTo: 9, DeleteAfter: 30}
	dm := &actions.DM{Recipients: []actions.Recipient{{TgID: 1, Name: "a"}}, Text: "看看", RecordURL: "https://x/records/5"}
	cases := []struct {
		name      string
		group     string
		asBan     bool
		req       actions.Request
		result    string
		reason    string
		effective string
	}{
		{"delete", actions.GroupTypeSupergroup, false, actions.Request{Action: actions.ActionDeleteMessage, MessageID: 5}, actions.ResultDryRun, "", ""},
		{"delete service", actions.GroupTypeSupergroup, false, actions.Request{Action: actions.ActionDeleteServiceMessage, MessageID: 5}, actions.ResultDryRun, "", ""},
		{"delete sent", actions.GroupTypeSupergroup, false, actions.Request{Action: actions.ActionDeleteSentMessage, MessageID: 5}, actions.ResultDryRun, "", ""},
		{"kick", actions.GroupTypeSupergroup, false, actions.Request{Action: actions.ActionKick, Target: user}, actions.ResultDryRun, "", ""},
		{"ban", actions.GroupTypeSupergroup, false, actions.Request{Action: actions.ActionBan, Target: user}, actions.ResultDryRun, "", ""},
		{"mute", actions.GroupTypeSupergroup, false, actions.Request{Action: actions.ActionMute, Target: user, Seconds: 60}, actions.ResultDryRun, "", ""},
		{"mute channel as ban", actions.GroupTypeSupergroup, true, actions.Request{Action: actions.ActionMute, Target: channel}, actions.ResultDryRun, "", actions.ActionBan},
		{"send", actions.GroupTypeSupergroup, false, actions.Request{Action: actions.ActionSendMessage, Message: msg}, actions.ResultDryRun, "", ""},
		{"dm", actions.GroupTypeSupergroup, false, actions.Request{Action: actions.ActionDMAdmins, DM: dm}, actions.ResultDryRun, "", ""},
		{"approve", actions.GroupTypeSupergroup, false, actions.Request{Action: actions.ActionApproveJoinRequest, Target: user}, actions.ResultDryRun, "", ""},
		{"decline", actions.GroupTypeSupergroup, false, actions.Request{Action: actions.ActionDeclineJoinRequest, Target: user}, actions.ResultDryRun, "", ""},
		{"mute basic group", actions.GroupTypeGroup, false, actions.Request{Action: actions.ActionMute, Target: user}, actions.ResultFailed, telegram.ReasonChatUnsupported, ""},
		{"mute channel off", actions.GroupTypeSupergroup, false, actions.Request{Action: actions.ActionMute, Target: channel}, actions.ResultFailed, actions.ReasonTargetUnsupported, ""},
		{"dm no recipient", actions.GroupTypeSupergroup, false, actions.Request{Action: actions.ActionDMAdmins, DM: &actions.DM{Text: "x"}}, actions.ResultFailed, actions.ReasonNoRecipient, ""},
		{"send empty", actions.GroupTypeSupergroup, false, actions.Request{Action: actions.ActionSendMessage, Message: &actions.Message{}}, actions.ResultFailed, actions.ReasonEmptyContent, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := setup(t, c.group, true, nil)
			req := c.req
			req.Group = e.info()
			req.Group.MuteChannelAsBan = c.asBan
			req.Source = bpSource
			res := e.svc.Plan(ctx, req)
			if res.Result != c.result || res.Reason != c.reason || res.Effective != c.effective {
				t.Fatalf("result %+v", res)
			}
			e.assertUntouched(t)
		})
	}
}

func TestPlanSendMatchesDo(t *testing.T) {
	ctx := context.Background()
	m := &actions.Message{Mentions: []actions.Mention{{TgID: 1, Name: "甲"}, {Username: "@bob"}, {TgID: 1, Name: "甲"}},
		Text: strings.Repeat("长", actions.MaxMessageLen), ReplyTo: 3}
	do := setup(t, actions.GroupTypeSupergroup, true, nil)
	dres := do.svc.Do(ctx, actions.Request{Action: actions.ActionSendMessage, Group: do.info(), BotID: actBot, Epoch: actEpoch, Source: bpSource, Message: m})
	if dres.Result != actions.ResultOK || len(do.tg.sent) != 1 {
		t.Fatalf("do %+v", dres)
	}
	pl := setup(t, actions.GroupTypeSupergroup, true, nil)
	pres := pl.svc.Plan(ctx, actions.Request{Action: actions.ActionSendMessage, Group: pl.info(), BotID: actBot, Epoch: actEpoch, Source: bpSource, Message: m})
	sent := do.tg.sent[0]
	if pres.Result != actions.ResultDryRun || pres.Text != sent.Text || !reflect.DeepEqual(pres.Entities, sent.Entities) ||
		pres.Truncated != dres.Truncated || !pres.Truncated {
		t.Fatalf("plan %+v, sent %+v", pres, sent)
	}
	pl.assertUntouched(t)
}

func TestPlanDoesNotCountRate(t *testing.T) {
	ctx := context.Background()
	e := setup(t, actions.GroupTypeSupergroup, true, nil)
	for i := 0; i < actions.DefaultSendPerMinute+3; i++ {
		res := e.svc.Plan(ctx, actions.Request{Action: actions.ActionSendMessage, Group: e.info(), BotID: actBot, Epoch: actEpoch, Source: bpSource, Message: &actions.Message{Text: "x"}})
		if res.Result != actions.ResultDryRun {
			t.Fatalf("plan %d %+v", i, res)
		}
		res = e.svc.Plan(ctx, actions.Request{Action: actions.ActionDMAdmins, Group: e.info(), BotID: actBot, Epoch: actEpoch, Source: bpSource,
			DM: &actions.DM{Recipients: []actions.Recipient{{TgID: 1}}, Text: "x"}})
		if res.Recipients[0].Result != actions.ResultDryRun || res.Recipients[0].Merged != 0 {
			t.Fatalf("plan dm %d %+v", i, res)
		}
	}
	res := e.svc.Do(ctx, actions.Request{Action: actions.ActionSendMessage, Group: e.info(), BotID: actBot, Epoch: actEpoch, Source: bpSource, Message: &actions.Message{Text: "x"}})
	if res.Result != actions.ResultOK {
		t.Fatalf("do after plans %+v", res)
	}
	dres := e.svc.Do(ctx, actions.Request{Action: actions.ActionDMAdmins, Group: e.info(), BotID: actBot, Epoch: actEpoch, Source: bpSource,
		DM: &actions.DM{Recipients: []actions.Recipient{{TgID: 1}}, Text: "x"}})
	if dres.Recipients[0].Result != actions.ResultOK || dres.Recipients[0].Merged != 0 {
		t.Fatalf("do dm after plans %+v", dres)
	}
}

func TestPlanDM(t *testing.T) {
	e := setup(t, actions.GroupTypeSupergroup, true, func(o *actions.Options) { o.DefaultLocale = "zh-CN" })
	res := e.svc.Plan(context.Background(), actions.Request{Action: actions.ActionDMAdmins, Group: e.info(), BotID: actBot, Epoch: actEpoch, Source: bpSource,
		DM: &actions.DM{Recipients: []actions.Recipient{{TgID: 1, Name: "a"}, {TgID: 2, Name: "b", Language: "en"}},
			Text: "看看", AboutDeleted: true, RecordURL: "https://rg.example/records/77"}})
	if res.Result != actions.ResultDryRun || len(res.Recipients) != 2 {
		t.Fatalf("result %+v", res)
	}
	for _, r := range res.Recipients {
		if r.Result != actions.ResultDryRun || !strings.Contains(r.Text, "https://rg.example/records/77") {
			t.Fatalf("recipient %+v", r)
		}
	}
	want := actions.ComposeDM(actions.DMParts{Lang: "en", GroupTitle: e.g.Title, BlueprintName: bpSource.BlueprintName, Body: "看看",
		AboutDeleted: true, RecordURL: "https://rg.example/records/77"})
	if res.Recipients[1].Text != want.Text {
		t.Fatalf("text %q, want %q", res.Recipients[1].Text, want.Text)
	}
	e.assertUntouched(t)
}
