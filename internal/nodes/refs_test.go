package nodes

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/material"
)

type cachingEnv struct {
	*fakeEnv
	seen map[int64]ProfileLookup
}

func (e *cachingEnv) Profile(ctx context.Context, target int64) ProfileLookup {
	if p, ok := e.seen[target]; ok {
		return p
	}
	p := e.fakeEnv.Profile(ctx, target)
	e.seen[target] = p
	return p
}

func (e *cachingEnv) Enrich(ctx context.Context, snap material.Snapshot, blocks []string, _ llmupstreams.LLMUpstreamRef) Enriched {
	var out Enriched
	out.Extra.SenderProfile, out.Missing = SenderProfile(ctx, e, snap, blocks)
	return out
}

func TestProfileOnDemand(t *testing.T) {
	k := mustKind(t, KindCondition)
	sender := ParticipantValue{ID: 1}
	reply := ParticipantValue{ID: 2}
	for _, tc := range []struct {
		expr    string
		calls   int
		targets []int64
	}{
		{`src.sender.bio contains "代发"`, 1, []int64{1}},
		{`src.sender != nil and src.sender.is_channel`, 0, nil},
		{`src.sender.is_bot or src.reply_sender.bio == ""`, 1, []int64{2}},
		{`let s = src.sender; s.is_bot`, 1, []int64{1}},
	} {
		env := &fakeEnv{profile: ProfileLookup{Data: &material.Profile{Bio: strp("代发广告")}}}
		_, err := k.Run(context.Background(), env, parseCond(t, tc.expr), map[string]Value{"src.sender": sender, "src.reply_sender": reply})
		if err != nil || env.profCalls != tc.calls || (tc.calls > 0 && env.targets[0] != tc.targets[0]) {
			t.Errorf("%s: calls %d targets %v err %v", tc.expr, env.profCalls, env.targets, err)
		}
	}

	env := &fakeEnv{profile: ProfileLookup{Data: &material.Profile{Bio: strp("代发广告")}}}
	res, err := k.Run(context.Background(), env, parseCond(t, `src.sender.bio contains "代发"`), map[string]Value{"src.sender": sender})
	if err != nil || res.Port != PortYes {
		t.Errorf("bio read: %+v %v", res, err)
	}

	off := &fakeEnv{profile: ProfileLookup{Status: ProfileSkipped}}
	res, err = k.Run(context.Background(), off, parseCond(t, `src.sender.bio == ""`), map[string]Value{"src.sender": sender})
	if err != nil || res.Port != PortYes {
		t.Errorf("profile off: %+v %v", res, err)
	}

	shared := &cachingEnv{fakeEnv: &fakeEnv{profile: ProfileLookup{Data: &material.Profile{Bio: strp("x")}},
		snap: material.Snapshot{Event: EventMessage, Message: &material.Message{ID: 1, From: &material.Person{ID: 1}}}}, seen: map[int64]ProfileLookup{}}
	if _, err := k.Run(context.Background(), shared, parseCond(t, `src.sender.bio == "x"`), map[string]Value{"src.sender": sender}); err != nil {
		t.Fatal(err)
	}
	dc := &DecisionConfig{Blocks: []string{material.BlockSender, material.BlockMessage}, Questions: []Question{{Name: "q", Type: llmclient.TypeYesNo}}}
	_, _ = mustKind(t, KindDecision).Run(context.Background(), shared, dc,
		map[string]Value{PortEvent: MessageValue{Message: shared.snap.Message, Current: true}})
	if shared.profCalls != 1 {
		t.Errorf("condition + decision profile calls %d", shared.profCalls)
	}
}

func TestPersonalChannelOnDemand(t *testing.T) {
	k := mustKind(t, KindCondition)
	sender := ParticipantValue{ID: 1}
	reply := ParticipantValue{ID: 2}
	for _, tc := range []struct {
		expr          string
		prof, chCalls int
		chTargets     []int64
	}{
		{`src.sender.bio contains "代发"`, 1, 0, nil},
		{`src.sender.personal_channel != nil`, 0, 1, []int64{1}},
		{`src.sender.personal_channel != nil and src.sender.personal_channel.subscribers < 10`, 0, 1, []int64{1}},
		{`src.sender.is_bot`, 0, 0, nil},
		{`let s = src.sender; s.is_channel`, 1, 1, []int64{1}},
		{`src.sender.personal_channel != nil or src.reply_sender.personal_channel != nil`, 0, 2, []int64{1, 2}},
	} {
		env := &fakeEnv{profile: ProfileLookup{Data: &material.Profile{Bio: strp("x")}}, channel: &PersonalChannel{ID: -100, Subscribers: 3}}
		_, err := k.Run(context.Background(), env, parseCond(t, tc.expr), map[string]Value{"src.sender": sender, "src.reply_sender": reply})
		if err != nil || env.profCalls != tc.prof || env.chCalls != tc.chCalls || !reflect.DeepEqual(env.chTargets, tc.chTargets) {
			t.Errorf("%s: profile %d channel %d %v err %v", tc.expr, env.profCalls, env.chCalls, env.chTargets, err)
		}
	}

	env := &fakeEnv{channel: &PersonalChannel{ID: -100, Subscribers: 3}}
	res, err := k.Run(context.Background(), env, parseCond(t, `src.sender.personal_channel != nil and src.sender.personal_channel.subscribers < 10`), map[string]Value{"src.sender": sender})
	if err != nil || res.Port != PortYes {
		t.Errorf("channel read: %+v %v", res, err)
	}
	env = &fakeEnv{}
	res, err = k.Run(context.Background(), env, parseCond(t, `src.sender.personal_channel == nil`), map[string]Value{"src.sender": sender})
	if err != nil || res.Port != PortYes {
		t.Errorf("no channel: %+v %v", res, err)
	}
}

func TestIsAdminField(t *testing.T) {
	k := mustKind(t, KindCondition)
	env := &fakeEnv{admins: []Admin{{TgID: 1}, {TgID: -1007}}}
	for _, tc := range []struct {
		name string
		p    ParticipantValue
		want string
	}{
		{"admin", ParticipantValue{ID: 1}, PortYes},
		{"member", ParticipantValue{ID: 2}, PortNo},
		{"channel never admin", ParticipantValue{ID: -1007, IsChannel: true}, PortNo},
	} {
		res, err := k.Run(context.Background(), env, parseCond(t, `src.sender.is_admin`), map[string]Value{"src.sender": tc.p})
		if err != nil || res.Port != tc.want {
			t.Errorf("%s: %+v %v", tc.name, res, err)
		}
	}
	res, err := k.Run(context.Background(), &fakeEnv{admins: []Admin{{TgID: 2}}}, parseCond(t, `src.sender.is_admin or src.reply_sender.is_admin`),
		map[string]Value{"src.sender": ParticipantValue{ID: 1}, "src.reply_sender": ParticipantValue{ID: 2}})
	if err != nil || res.Port != PortYes {
		t.Errorf("reply_sender: %+v %v", res, err)
	}
}

func TestApplicantBioNotLooked(t *testing.T) {
	bio := "申请里带的"
	raw, _ := json.Marshal(map[string]string{"expr": `src.applicant.bio == "申请里带的"`})
	c, errs := mustKind(t, KindCondition).ParseConfig(raw, &Source{Ref: "src", Config: &EventSourceConfig{Event: EventJoinRequest}})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	env := &fakeEnv{profile: ProfileLookup{Data: &material.Profile{Bio: strp("查到的")}}}
	res, err := mustKind(t, KindCondition).Run(context.Background(), env, c, map[string]Value{"src.applicant": ParticipantValue{ID: 201, Bio: &bio}})
	if err != nil || res.Port != PortYes || env.profCalls != 0 {
		t.Fatalf("%+v %v calls %d", res, err, env.profCalls)
	}
}
