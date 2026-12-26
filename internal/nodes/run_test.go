package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/material"
)

type fakeEnv struct {
	runAt     int64
	snap      material.Snapshot
	profile   ProfileLookup
	profCalls int
	targets   []int64
	reqs      []llmupstreams.InvokeRequest
	res       llmupstreams.InvokeResult
	err       error
	stopped   bool
	acts      []actions.Request
	actRes    actions.Result
	deleted   map[int]bool
	admins    []Admin
	recordURL string
	channel   *PersonalChannel
	chCalls   int
	chTargets []int64
	enriched  Enriched
	enrichIn  []enrichCall
}

type enrichCall struct {
	snap   material.Snapshot
	blocks []string
	ref    llmupstreams.LLMUpstreamRef
}

func (e *fakeEnv) Enrich(ctx context.Context, snap material.Snapshot, blocks []string, ref llmupstreams.LLMUpstreamRef) Enriched {
	e.enrichIn = append(e.enrichIn, enrichCall{snap, blocks, ref})
	out := e.enriched
	out.Extra.SenderProfile, out.Missing = SenderProfile(ctx, e, snap, blocks)
	return out
}

func (e *fakeEnv) Snapshot() material.Snapshot { return e.snap }
func (e *fakeEnv) Profile(_ context.Context, target int64) ProfileLookup {
	e.profCalls++
	e.targets = append(e.targets, target)
	return e.profile
}
func (e *fakeEnv) PersonalChannel(_ context.Context, p ParticipantValue) *PersonalChannel {
	e.chCalls++
	e.chTargets = append(e.chTargets, p.ID)
	return e.channel
}
func (e *fakeEnv) Invoke(_ context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
	e.reqs = append(e.reqs, req)
	return e.res, e.err
}
func (e *fakeEnv) StopFolder()    { e.stopped = true }
func (e *fakeEnv) TaskID() string { return "task-1" }
func (e *fakeEnv) GroupID() int64 { return 42 }
func (e *fakeEnv) Act(_ context.Context, req actions.Request) actions.Result {
	e.acts = append(e.acts, req)
	return e.actRes
}
func (e *fakeEnv) Group() GroupInfo {
	return GroupInfo{ID: 42, ChatID: e.snap.Chat.ID, Type: e.snap.Chat.Type, Title: e.snap.Chat.Title}
}
func (e *fakeEnv) Admins(context.Context) ([]Admin, error) { return e.admins, nil }
func (e *fakeEnv) Deleted(id int) bool                     { return e.deleted[id] }
func (e *fakeEnv) RecordURL() string                       { return e.recordURL }
func (e *fakeEnv) RunAt() int64                            { return e.runAt }
func (e *fakeEnv) KV(context.Context, KVRequest) (KVOutcome, error) {
	return KVOutcome{}, nil
}

func runSnap() material.Snapshot {
	return material.Snapshot{
		V:     material.SchemaVersion,
		Event: material.EventMessage,
		Chat:  material.Chat{ID: -1001, Type: "supergroup"},
		Message: &material.Message{
			ID:   7,
			From: &material.Person{ID: 9, Name: "Alice"},
			Text: "buy now",
		},
	}
}

func decisionCfg(blocks ...string) *DecisionConfig {
	return &DecisionConfig{
		LLMUpstream: llmupstreams.LLMUpstreamRef{Kind: UpstreamGroup, ID: 3},
		Model:       llmupstreams.ModelChoice{ModelID: "m-1"},
		Blocks:      blocks,
		Questions: []Question{
			{Name: "spam", Type: llmclient.TypeYesNo, Instructions: "is it spam", Yes: "sells", No: "chat"},
			{Name: "kind", Type: llmclient.TypeChoice, Instructions: "what", Options: []Option{{Name: "ad", Description: "advert"}, {Name: "chat"}}},
		},
	}
}

func curMsg(env *fakeEnv) map[string]Value {
	return map[string]Value{PortEvent: MessageValue{Message: env.snap.Message, Current: true}}
}

func TestSourceAndRecordRun(t *testing.T) {
	env := &fakeEnv{snap: runSnap()}
	res, err := mustKind(t, KindEventSource).Run(context.Background(), env, &EventSourceConfig{Event: EventMessage}, nil)
	want := map[string]Value{
		VarMessage:      MessageValue{Message: env.snap.Message, Current: true},
		VarSender:       ParticipantValue{ID: 9, Name: "Alice"},
		VarReplyMessage: nil,
		VarReplySender:  nil,
	}
	if err != nil || res.Port != PortOut || res.Step.Decision != nil || !reflect.DeepEqual(res.Vars, want) {
		t.Fatalf("source = %+v %v", res, err)
	}
	join := &material.Join{Member: material.Person{ID: 5}, Actor: material.Person{ID: 5}}
	jenv := &fakeEnv{snap: material.Snapshot{Event: EventMemberJoin, Join: join}}
	res, err = mustKind(t, KindEventSource).Run(context.Background(), jenv, &EventSourceConfig{Event: EventMemberJoin}, nil)
	wantJ := map[string]Value{VarMemberJoin: JoinValue{Join: join}, VarMember: ParticipantValue{ID: 5}, VarInviter: nil}
	if err != nil || res.Port != PortOut || !reflect.DeepEqual(res.Vars, wantJ) {
		t.Fatalf("join source = %+v %v", res, err)
	}
	res, err = mustKind(t, KindRecordSink).Run(context.Background(), env, &RecordSinkConfig{}, nil)
	if err != nil || res.Port != PortOut || res.Step.Decision != nil || res.Vars != nil {
		t.Fatalf("record = %+v %v", res, err)
	}
}

func TestDecisionRunOK(t *testing.T) {
	bio := "bio text"
	in, outTok := int64(10), int64(2)
	ans := map[string]llmclient.Answer{"spam": {Yes: true}}
	env := &fakeEnv{
		snap:    runSnap(),
		profile: ProfileLookup{Data: &material.Profile{Bio: &bio}, Status: "ok"},
		res: llmupstreams.InvokeResult{Answers: ans, Model: "m-1", LLMUpstreamName: "Jev", Response: json.RawMessage(`{"r":1}`), ResponseTruncated: true, InputTokens: &in, OutputTokens: &outTok,
			Duration: time.Second, KeyType: "group", Requests: 1},
	}
	cfg := decisionCfg("message", "sender")
	env.res.Protocol = llmclient.ProtocolJev
	res, err := mustKind(t, KindDecision).Run(context.Background(), env, cfg, curMsg(env))
	if err != nil || res.Port != PortOut {
		t.Fatalf("run = %q %v", res.Port, err)
	}
	out := res.Step
	if env.profCalls != 1 || len(env.reqs) != 1 || !reflect.DeepEqual(env.targets, []int64{9}) {
		t.Fatalf("profile calls %d %v, invokes %d", env.profCalls, env.targets, len(env.reqs))
	}
	wantV := DecisionValue{Protocol: llmclient.ProtocolJev, Questions: cfg.Questions, Answers: ans}
	if !reflect.DeepEqual(res.Vars, map[string]Value{PortResult: wantV}) {
		t.Fatalf("vars = %+v", res.Vars)
	}
	req := env.reqs[0]
	if req.TaskRef != "task-1" || req.GroupID != 42 || req.LLMUpstream != cfg.LLMUpstream || req.Model.ModelID != "m-1" {
		t.Fatalf("req = %+v", req)
	}
	wantQ := []llmclient.Question{
		{ID: "spam", Type: llmclient.TypeYesNo, Instructions: "is it spam", Yes: "sells", No: "chat"},
		{ID: "kind", Type: llmclient.TypeChoice, Instructions: "what", Options: []llmclient.Option{{Name: "ad", Description: "advert"}, {Name: "chat"}}},
	}
	if !reflect.DeepEqual(req.Questions, wantQ) {
		t.Fatalf("questions = %+v", req.Questions)
	}
	want, err := material.Render(env.snap, cfg.Blocks, material.Extra{SenderProfile: env.profile.Data})
	if err != nil {
		t.Fatal(err)
	}
	d := out.Decision
	if string(req.Content) != string(want) || string(d.Material) != string(want) || !strings.Contains(string(want), "bio text") {
		t.Fatalf("material = %s", d.Material)
	}
	if !reflect.DeepEqual(d.Answers, ans) || d.Model != "m-1" || d.KeyType != "group" || d.Requests != 1 ||
		*d.InputTokens != 10 || *d.OutputTokens != 2 || d.Duration != time.Second || len(d.Missing) != 0 || d.LLMUpstream != cfg.LLMUpstream || d.LLMUpstreamName != "Jev" || string(d.Response) != `{"r":1}` || !d.ResponseTruncated {
		t.Fatalf("out = %+v", d)
	}
}

func TestDecisionRunProfile(t *testing.T) {
	for _, tc := range []struct {
		name    string
		blocks  []string
		status  string
		calls   int
		missing []Missing
	}{
		{"no sender block", []string{"message"}, "failed", 0, nil},
		{"skipped", []string{"sender"}, ProfileSkipped, 1, nil},
		{"failed", []string{"sender"}, "failed", 1, []Missing{{"sender", "failed"}}},
		{"not found", []string{"sender"}, "not_found", 1, []Missing{{"sender", "failed"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := &fakeEnv{snap: runSnap(), profile: ProfileLookup{Status: tc.status}}
			res, err := mustKind(t, KindDecision).Run(context.Background(), env, decisionCfg(tc.blocks...), curMsg(env))
			out := res.Step
			if err != nil {
				t.Fatal(err)
			}
			if env.profCalls != tc.calls || !reflect.DeepEqual(out.Decision.Missing, tc.missing) {
				t.Fatalf("calls %d missing %+v", env.profCalls, out.Decision.Missing)
			}
		})
	}
}

func TestDecisionRunInvokeError(t *testing.T) {
	boom := errors.New("boom")
	env := &fakeEnv{snap: runSnap(), err: boom,
		res: llmupstreams.InvokeResult{Model: "m-1", KeyType: "platform", Requests: 2, Duration: time.Millisecond,
			Answers: map[string]llmclient.Answer{"x": {}}}}
	res, err := mustKind(t, KindDecision).Run(context.Background(), env, decisionCfg("message"), curMsg(env))
	if !errors.Is(err, boom) || res.Port != "" || res.Vars != nil {
		t.Fatalf("run = %+v %v", res, err)
	}
	out := res.Step
	d := out.Decision
	if d == nil || len(d.Material) == 0 || d.KeyType != "platform" || d.Requests != 2 || d.Duration != time.Millisecond || d.Answers != nil {
		t.Fatalf("out = %+v", d)
	}
	var v map[string]json.RawMessage
	if json.Unmarshal(d.Material, &v) != nil || v["message"] == nil {
		t.Fatalf("material = %s", d.Material)
	}
}

func TestDecisionRunBadConfig(t *testing.T) {
	if _, err := mustKind(t, KindDecision).Run(context.Background(), &fakeEnv{}, &RecordSinkConfig{}, nil); err == nil {
		t.Fatal("want error")
	}
	if _, err := mustKind(t, KindDecision).Run(context.Background(), &fakeEnv{}, decisionCfg("message"), nil); err == nil {
		t.Fatal("want error for missing event")
	}
}

func TestDecisionRunJoinAndSenderChat(t *testing.T) {
	join := &material.Join{Member: material.Person{ID: 5}}
	env := &fakeEnv{snap: material.Snapshot{V: material.SchemaVersion, Event: EventMemberJoin, Chat: material.Chat{ID: -1001}, Join: join}}
	if _, err := mustKind(t, KindDecision).Run(context.Background(), env, decisionCfg("member"), map[string]Value{PortEvent: JoinValue{Join: join}}); err != nil {
		t.Fatal(err)
	}
	snap := runSnap()
	snap.Message.SenderChat = &material.Chat{ID: -2002}
	env2 := &fakeEnv{snap: snap}
	if _, err := mustKind(t, KindDecision).Run(context.Background(), env2, decisionCfg("sender"), curMsg(env2)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(env.targets, []int64{5}) || !reflect.DeepEqual(env2.targets, []int64{-2002}) {
		t.Fatalf("targets %v %v", env.targets, env2.targets)
	}
}

func TestStopRun(t *testing.T) {
	env := &fakeEnv{}
	res, err := mustKind(t, KindStop).Run(context.Background(), env, &StopConfig{}, nil)
	if err != nil || res.Port != PortOut || res.Step.Decision != nil || !env.stopped {
		t.Fatalf("stop = %+v %v stopped=%v", res, err, env.stopped)
	}
}

func TestSourceVars(t *testing.T) {
	group := material.Chat{ID: -1001, Type: "supergroup"}
	alice := &material.Person{ID: 9, Name: "Alice"}
	bob := &material.Person{ID: 11, Name: "Bob"}
	channel := &material.Chat{ID: -1007, Type: "channel"}
	p := func(id int64) Value {
		return map[int64]Value{
			9:     ParticipantValue{ID: 9, Name: "Alice"},
			11:    ParticipantValue{ID: 11, Name: "Bob"},
			-1007: ParticipantValue{ID: -1007, IsChannel: true},
		}[id]
	}
	for _, tc := range []struct {
		name                string
		msg                 *material.Message
		sender, replySender Value
		reply               bool
	}{
		{"from only", &material.Message{ID: 1, From: alice}, p(9), nil, false},
		{"neither", &material.Message{ID: 1}, nil, nil, false},
		{"channel identity", &material.Message{ID: 1, From: &material.Person{ID: 136817688}, SenderChat: channel}, p(-1007), nil, false},
		{"anonymous admin", &material.Message{ID: 1, From: &material.Person{ID: 1087968824}, SenderChat: &group}, nil, nil, false},
		{"reply", &material.Message{ID: 2, From: alice, Reply: &material.Message{ID: 1, From: bob}}, p(9), p(11), true},
		{"reply to anonymous admin", &material.Message{ID: 2, From: alice, Reply: &material.Message{ID: 1, SenderChat: &group}}, p(9), nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := &fakeEnv{snap: material.Snapshot{Event: EventMessage, Chat: group, Message: tc.msg}}
			res, err := mustKind(t, KindEventSource).Run(context.Background(), env, &EventSourceConfig{Event: EventMessage}, nil)
			if err != nil {
				t.Fatal(err)
			}
			var reply Value
			if tc.reply {
				reply = MessageValue{Message: tc.msg.Reply}
			}
			want := map[string]Value{
				VarMessage:      MessageValue{Message: tc.msg, Current: true},
				VarSender:       tc.sender,
				VarReplyMessage: reply,
				VarReplySender:  tc.replySender,
			}
			if !reflect.DeepEqual(res.Vars, want) {
				t.Fatalf("vars = %+v, want %+v", res.Vars, want)
			}
		})
	}
	for _, tc := range []struct {
		name    string
		join    material.Join
		inviter Value
	}{
		{"self", material.Join{Member: *alice, Actor: *alice}, nil},
		{"added", material.Join{Member: *alice, Actor: *bob}, p(11)},
		{"invite link", material.Join{Member: *alice, Actor: *alice, InviteLink: &material.InviteLink{Creator: *bob}}, nil},
		{"join request", material.Join{Member: *alice, Actor: *bob, ViaJoinRequest: true}, nil},
	} {
		t.Run("join "+tc.name, func(t *testing.T) {
			env := &fakeEnv{snap: material.Snapshot{Event: EventMemberJoin, Chat: group, Join: &tc.join}}
			res, err := mustKind(t, KindEventSource).Run(context.Background(), env, &EventSourceConfig{Event: EventMemberJoin}, nil)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]Value{VarMemberJoin: JoinValue{Join: &tc.join}, VarMember: p(9), VarInviter: tc.inviter}
			if !reflect.DeepEqual(res.Vars, want) {
				t.Fatalf("vars = %+v, want %+v", res.Vars, want)
			}
		})
	}
}

func TestDecisionRunReplyMessage(t *testing.T) {
	snap := runSnap()
	quote := "q"
	replied := &material.Message{ID: 3, From: &material.Person{ID: 11, Name: "Bob"}, Text: "earlier", Reply: &material.Message{ID: 1, Text: "older"}}
	snap.Message.Reply, snap.Message.Quote = replied, &quote
	env := &fakeEnv{snap: snap, profile: ProfileLookup{Status: ProfileSkipped}}
	res, err := mustKind(t, KindDecision).Run(context.Background(), env, decisionCfg("message", "reply", "sender"), map[string]Value{PortEvent: MessageValue{Message: replied}})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(res.Step.Decision.Material, &m); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(m["message"]), "earlier") || strings.Contains(string(m["message"]), "buy now") || (len(m["reply"]) != 0 && string(m["reply"]) != "null") {
		t.Fatalf("material = %s", res.Step.Decision.Material)
	}
	if !reflect.DeepEqual(env.targets, []int64{11}) || replied.Reply == nil || env.snap.Message.Reply != replied {
		t.Fatalf("targets %v, replied mutated %+v", env.targets, replied)
	}
}

func TestActionError(t *testing.T) {
	var err error = &ActionError{Reason: "no_restrict_right", Raw: "not enough rights"}
	var ae *ActionError
	if !errors.As(err, &ae) || ae.Reason != "no_restrict_right" || !strings.Contains(err.Error(), "no_restrict_right") {
		t.Fatalf("%v", err)
	}
}

func TestJoinRequestSourceAndDecision(t *testing.T) {
	r := &material.JoinRequest{Applicant: material.Person{ID: 201, Name: "张三"}, Bio: "代发", InviteLink: &material.InviteLink{Name: "官网"}}
	env := &fakeEnv{snap: material.Snapshot{V: material.SchemaVersion, Event: EventJoinRequest, Chat: material.Chat{ID: -1001, Type: "supergroup"}, JoinRequest: r},
		res: llmupstreams.InvokeResult{Answers: map[string]llmclient.Answer{}}}
	res, err := mustKind(t, KindEventSource).Run(context.Background(), env, &EventSourceConfig{Event: EventJoinRequest}, nil)
	bio := "代发"
	want := map[string]Value{VarJoinRequest: JoinRequestValue{JoinRequest: r}, VarApplicant: ParticipantValue{ID: 201, Name: "张三", Bio: &bio}}
	if err != nil || !reflect.DeepEqual(res.Vars, want) {
		t.Fatalf("vars = %+v %v", res.Vars, err)
	}
	if _, err := mustKind(t, KindDecision).Run(context.Background(), env, decisionCfg("member", "join_request"), map[string]Value{PortEvent: JoinRequestValue{JoinRequest: r}}); err != nil {
		t.Fatal(err)
	}
	if env.profCalls != 0 || len(env.reqs) != 1 {
		t.Fatalf("profile calls %d reqs %d", env.profCalls, len(env.reqs))
	}
	if got, want := string(env.reqs[0].Content), `{"member":{"name":"张三","username":null,"is_bot":false,"is_premium":false,"bio":"代发"},"join_request":{"invite_link_name":"官网"}}`; got != want {
		t.Errorf("material %s", got)
	}
}

func TestDecisionRunReferences(t *testing.T) {
	snap := runSnap()
	snap.Message.Text = "see @ch_a and @gone"
	snap.Message.Entities = []material.Entity{{Type: "mention", Offset: 4, Length: 5}, {Type: "mention", Offset: 14, Length: 5}}
	cfg := decisionCfg("message", "sender")
	for _, tc := range []struct {
		name     string
		refs     map[string]*material.RefProfile
		bioLinks map[string][]material.BioLink
		want     []string
		absent   []string
	}{
		{"on", map[string]*material.RefProfile{"username:ch_a": {Kind: "channel", Name: "A", About: "ad"}},
			map[string][]material.BioLink{"sender": {{Text: "@ch_b", Profile: &material.RefProfile{Kind: "channel", Name: "B"}}}},
			[]string{`"profile":{"kind":"channel","name":"A","description":"ad"}`, `"profile":null`, `"links":[{"text":"@ch_b"`}, nil},
		{"off", nil, nil, nil, []string{`"profile"`, `"links"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := &fakeEnv{snap: snap, profile: ProfileLookup{Status: ProfileSkipped},
				enriched: Enriched{Extra: material.Extra{References: tc.refs, BioLinks: tc.bioLinks}}}
			res, err := mustKind(t, KindDecision).Run(context.Background(), env, cfg, curMsg(env))
			if err != nil || res.Port != PortOut {
				t.Fatalf("run %+v %v", res, err)
			}
			if len(env.enrichIn) != 1 || env.enrichIn[0].ref != cfg.LLMUpstream || !reflect.DeepEqual(env.enrichIn[0].blocks, cfg.Blocks) || env.enrichIn[0].snap.Message.Text != snap.Message.Text {
				t.Fatalf("enrich calls %+v", env.enrichIn)
			}
			mat := string(env.reqs[0].Content)
			for _, w := range tc.want {
				if !strings.Contains(mat, w) {
					t.Errorf("material lacks %s: %s", w, mat)
				}
			}
			for _, w := range tc.absent {
				if strings.Contains(mat, w) {
					t.Errorf("material has %s: %s", w, mat)
				}
			}
			if len(res.Step.Decision.Missing) != 0 {
				t.Fatalf("missing %+v", res.Step.Decision.Missing)
			}
		})
	}
}

func TestDecisionRunImages(t *testing.T) {
	imgs := []llmclient.Image{{Ref: "img_0000000a", PNG: []byte("a")}, {Ref: "img_0000000b", PNG: []byte("b")}}
	for _, tc := range []struct {
		name     string
		enriched Enriched
		want     *ImagesOutput
		reqImgs  []llmclient.Image
	}{
		{"off", Enriched{}, nil, nil},
		{"sent", Enriched{Images: imgs, Used: map[string]string{"img_0000000a": "i1", "img_0000000b": "i2"}},
			&ImagesOutput{Sent: []SentImage{{Ref: "img_0000000a", Image: "i1"}, {Ref: "img_0000000b", Image: "i2"}}}, imgs},
		{"none fetched", Enriched{Used: map[string]string{}}, &ImagesOutput{Sent: []SentImage{}}, nil},
		{"disallowed", Enriched{NoImages: ReasonLLMUpstreamDisallowsImages},
			&ImagesOutput{Sent: []SentImage{}, Reason: ReasonLLMUpstreamDisallowsImages}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := &fakeEnv{snap: runSnap(), enriched: tc.enriched,
				res: llmupstreams.InvokeResult{Protocol: llmclient.ProtocolJev, Answers: map[string]llmclient.Answer{"spam": {Yes: true}}}}
			res, err := mustKind(t, KindDecision).Run(context.Background(), env, decisionCfg("message"), curMsg(env))
			if err != nil || res.Port != PortOut {
				t.Fatalf("run %+v %v", res, err)
			}
			if !reflect.DeepEqual(res.Step.Images, tc.want) {
				t.Fatalf("images %+v want %+v", res.Step.Images, tc.want)
			}
			if len(env.reqs) != 1 || !reflect.DeepEqual(env.reqs[0].Images, tc.reqImgs) {
				t.Fatalf("req images %+v", env.reqs)
			}
		})
	}
}

func TestTemplateReadsPersonalChannel(t *testing.T) {
	ctx := context.Background()
	sender := ParticipantValue{ID: 9, Name: "Alice"}
	ok := actions.Result{Result: actions.ResultOK, SentMessageID: 1}
	env := &fakeEnv{snap: runSnap(), actRes: ok, channel: &PersonalChannel{ID: -100, Title: "Chan"}}
	_, err := mustKind(t, KindSendMessage).Run(ctx, env, sendCfg(t, map[string]any{"text": "{{ src.sender.personal_channel.title }}"}),
		map[string]Value{"src.sender": sender})
	if err != nil || env.chCalls != 1 || env.acts[0].Message.Text != "Chan" {
		t.Fatalf("send_message %+v calls %d %v", env.acts, env.chCalls, err)
	}
	env = &fakeEnv{snap: runSnap(), actRes: ok}
	_, err = mustKind(t, KindSendMessage).Run(ctx, env, sendCfg(t, map[string]any{"text": "{{ src.sender.name }}"}), map[string]Value{"src.sender": sender})
	if err != nil || env.chCalls != 0 {
		t.Fatalf("not read: calls %d %v", env.chCalls, err)
	}
}
