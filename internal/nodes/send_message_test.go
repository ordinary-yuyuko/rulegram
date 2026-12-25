package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/condexpr"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
)

func sendCfg(t *testing.T, cfg map[string]any) *SendMessageConfig {
	t.Helper()
	base := map[string]any{"text": "", "mention_admins": false, "mentions": []any{}, "delete_after": 0}
	for k, v := range cfg {
		base[k] = v
	}
	raw, _ := json.Marshal(base)
	c, errs := mustKind(t, KindSendMessage).ParseConfig(raw, condSrc())
	if len(errs) > 0 {
		t.Fatalf("ParseConfig(%s) errs %+v", raw, errs)
	}
	return c.(*SendMessageConfig)
}

func TestSendMessagePorts(t *testing.T) {
	k := mustKind(t, KindSendMessage)
	if k.RefPrefix() != "a" || !k.AcceptsNil() || k.RefVar("x") != "" {
		t.Fatalf("prefix %q acceptsNil %v", k.RefPrefix(), k.AcceptsNil())
	}
	if _, ok := k.Shape(nil, ""); ok {
		t.Fatal("has a shape")
	}
	c := sendCfg(t, map[string]any{"text": "{{ d1.ad.answer }} {{ src.sender.name }} {{ reply.x.answer }}"})
	ports := k.Ports(c)
	names := map[string]Port{}
	for _, p := range ports {
		if _, dup := names[p.Name]; dup {
			t.Fatalf("duplicate port %s in %+v", p.Name, ports)
		}
		names[p.Name] = p
	}
	for _, want := range []Port{
		{Name: PortIn, Kind: PortExecIn, Required: true},
		{Name: PortOut, Kind: PortExecOut},
		{Name: "@mention", Kind: PortDataIn, Type: TypeParticipant},
		{Name: "@reply", Kind: PortDataIn, Type: TypeMessage},
		{Name: "d1", Kind: PortDataIn, Type: TypeRef, Required: true},
		{Name: "src.sender", Kind: PortDataIn, Type: TypeRef, Required: true},
		{Name: "reply", Kind: PortDataIn, Type: TypeRef, Required: true},
	} {
		if names[want.Name] != want {
			t.Errorf("port %s = %+v", want.Name, names[want.Name])
		}
	}
	if len(ports) != 7 {
		t.Errorf("ports %+v", ports)
	}
	if got := c.RefTexts(); !reflect.DeepEqual(got, []RefText{{Field: "text", Text: c.Text, Template: true}}) {
		t.Errorf("RefTexts %+v", got)
	}
	var _ RefConfig = c
}

func TestSendMessageConfig(t *testing.T) {
	k := mustKind(t, KindSendMessage)
	parse := func(cfg map[string]any) (Config, []FieldError) {
		base := map[string]any{"text": "", "mention_admins": false, "mentions": []any{}, "delete_after": 0}
		for key, v := range cfg {
			base[key] = v
		}
		raw, _ := json.Marshal(base)
		return k.ParseConfig(raw, condSrc())
	}
	c, errs := k.ParseConfig(json.RawMessage(`{"text": "", "mention_admins": false, "mentions": [], "delete_after": 0}`), condSrc())
	if len(errs) != 0 || !reflect.DeepEqual(c, &SendMessageConfig{Mentions: []MentionSpec{}, SrcRef: "src", src: refSource{Ref: "src", Event: EventMessage}}) {
		t.Fatalf("new value %+v %+v", c, errs)
	}

	c, errs = parse(map[string]any{"mention_admins": true, "delete_after": MaxDeleteAfter,
		"mentions": []any{map[string]any{"id": 5001}, map[string]any{"username": "@Someone"}}})
	sc, _ := c.(*SendMessageConfig)
	if len(errs) != 0 || !sc.MentionAdmins || sc.DeleteAfter != 169200 ||
		!reflect.DeepEqual(sc.Mentions, []MentionSpec{{ID: 5001}, {Username: "Someone"}}) {
		t.Fatalf("full %+v %+v", c, errs)
	}

	many := make([]any, 21)
	for i := range many {
		many[i] = map[string]any{"id": i + 1}
	}
	for _, tc := range []struct {
		name string
		cfg  map[string]any
		want []FieldError
	}{
		{"too many", map[string]any{"mentions": many}, []FieldError{{Path: "mentions", Code: CodeTooMany}}},
		{"dup username", map[string]any{"mentions": []any{map[string]any{"username": "someone"}, map[string]any{"username": "SomeOne"}}},
			[]FieldError{{Path: "mentions/1", Code: CodeDuplicate}}},
		{"dup id", map[string]any{"mentions": []any{map[string]any{"id": 1}, map[string]any{"id": 1}}},
			[]FieldError{{Path: "mentions/1", Code: CodeDuplicate}}},
		{"space", map[string]any{"mentions": []any{map[string]any{"username": "a b"}}},
			[]FieldError{{Path: "mentions/0/username", Code: CodeInvalidChars}}},
		{"short", map[string]any{"mentions": []any{map[string]any{"username": "abc"}}},
			[]FieldError{{Path: "mentions/0/username", Code: CodeInvalidChars}}},
		{"both", map[string]any{"mentions": []any{map[string]any{"id": 1, "username": "someone"}}},
			[]FieldError{{Path: "mentions/0", Code: CodeRequired}}},
		{"neither", map[string]any{"mentions": []any{map[string]any{}}},
			[]FieldError{{Path: "mentions/0", Code: CodeRequired}}},
		{"delete_after", map[string]any{"delete_after": 169201}, []FieldError{{Path: "delete_after", Code: CodeOutOfRange}}},
		{"delete_after negative", map[string]any{"delete_after": -1}, []FieldError{{Path: "delete_after", Code: CodeOutOfRange}}},
	} {
		if _, errs := parse(tc.cfg); !reflect.DeepEqual(errs, tc.want) {
			t.Errorf("%s: %+v", tc.name, errs)
		}
	}

	_, errs = parse(map[string]any{"text": "a {{ src.sender.name"})
	if len(errs) != 1 || errs[0].Path != "text" || errs[0].Code != condexpr.CodeTplUnclosed || errs[0].From == nil || *errs[0].From != 2 {
		t.Errorf("unclosed %+v", errs)
	}
	if _, errs := k.ParseConfig(json.RawMessage(`{}`), condSrc()); len(errs) != 4 {
		t.Errorf("missing fields %+v", errs)
	}
}

func TestSendMessageRun(t *testing.T) {
	ctx := context.Background()
	k := mustKind(t, KindSendMessage)
	ok := actions.Result{Result: actions.ResultOK, SentMessageID: 4410}
	admins := []Admin{
		{TgID: 5002, Name: "管理", Type: "administrator"},
		{TgID: 5001, Name: "群主", Username: "boss", Type: "owner"},
	}
	sender := ParticipantValue{ID: 9, Name: "Alice"}

	env := &fakeEnv{snap: runSnap(), actRes: ok, admins: admins}
	c := sendCfg(t, map[string]any{"text": "{{ src.sender.name }} 的消息已删除", "mention_admins": true, "delete_after": 60,
		"mentions": []any{map[string]any{"id": 5002}, map[string]any{"id": 777}, map[string]any{"username": "someone"}}})
	msg := MessageValue{Message: env.snap.Message, Current: true}
	res, err := k.Run(ctx, env, c, map[string]Value{"src.sender": sender, PortMention: ParticipantValue{ID: 3, Name: "C", Username: "cc"}, PortReply: msg})
	if err != nil || res.Port != PortOut {
		t.Fatalf("run %+v %v", res, err)
	}
	wantMentions := []actions.Mention{
		{TgID: 3, Name: "C", Username: "cc", Source: actions.MentionEvent},
		{TgID: 5001, Name: "群主", Username: "boss", Source: actions.MentionAdmins},
		{TgID: 5002, Name: "管理", Source: actions.MentionAdmins},
		{TgID: 5002, Name: "管理", Source: actions.MentionFixed},
		{Username: "someone", Source: actions.MentionFixed},
	}
	if len(env.acts) != 1 {
		t.Fatalf("acts %+v", env.acts)
	}
	req := env.acts[0]
	if req.Action != KindSendMessage || req.Message == nil || req.Message.Text != "Alice 的消息已删除" || req.Message.ReplyTo != 7 ||
		req.Message.DeleteAfter != 60 || !reflect.DeepEqual(req.Message.Mentions, wantMentions) {
		t.Fatalf("req %+v", req.Message)
	}
	tr := res.Step.Action
	if tr.Text != "Alice 的消息已删除" || *tr.MessageID != 4410 || *tr.ReplyTo != 7 || *tr.DeleteAfter != 60 || tr.Truncated ||
		!reflect.DeepEqual(tr.Mentions, wantMentions) || tr.Result != actions.ResultOK ||
		!reflect.DeepEqual(tr.Reads, []condexpr.Read{{Path: "src.sender.name", Value: "Alice"}}) {
		t.Fatalf("trace %+v", tr)
	}

	env = &fakeEnv{snap: runSnap(), actRes: ok, admins: admins}
	res, err = k.Run(ctx, env, sendCfg(t, map[string]any{"text": "hi", "mention_admins": true}),
		map[string]Value{PortMention: ParticipantValue{ID: 5002, Name: "管理"}})
	wantBoth := []actions.Mention{
		{TgID: 5002, Name: "管理", Source: actions.MentionEvent},
		{TgID: 5001, Name: "群主", Username: "boss", Source: actions.MentionAdmins},
		{TgID: 5002, Name: "管理", Source: actions.MentionAdmins},
	}
	if err != nil || !reflect.DeepEqual(res.Step.Action.Mentions, wantBoth) {
		t.Fatalf("sender is admin %+v %v", res.Step.Action.Mentions, err)
	}

	env = &fakeEnv{snap: runSnap(), actRes: actions.Result{Result: actions.ResultOK, SentMessageID: 1, Truncated: true}, deleted: map[int]bool{7: true}}
	c = sendCfg(t, map[string]any{"text": "hi"})
	res, err = k.Run(ctx, env, c, map[string]Value{PortMention: nil, PortReply: msg})
	if err != nil || env.acts[0].Message.ReplyTo != 0 || len(env.acts[0].Message.Mentions) != 0 || res.Step.Action.ReplyTo != nil || !res.Step.Action.Truncated {
		t.Fatalf("deleted reply %+v %v", env.acts, err)
	}

	env = &fakeEnv{snap: runSnap(), actRes: ok}
	res, err = k.Run(ctx, env, sendCfg(t, map[string]any{"text": "{{ 1 / 0 }}"}), map[string]Value{})
	var ee *ExprError
	if !errors.As(err, &ee) || len(env.acts) != 0 || res.Step.Action.Error == nil {
		t.Fatalf("expr error %+v %v", res, err)
	}

	env = &fakeEnv{snap: runSnap(), actRes: ok}
	res, err = k.Run(ctx, env, sendCfg(t, map[string]any{"text": "[{{ src.reply_sender.name }}]"}), map[string]Value{"src.reply_sender": nil})
	if err != nil || env.acts[0].Message.Text != "[]" ||
		!reflect.DeepEqual(res.Step.Action.Reads, []condexpr.Read{{Path: "src.reply_sender.name", Nil: true, NilAt: "src.reply_sender"}}) {
		t.Fatalf("nil segment %+v %v", res.Step.Action, err)
	}

	env = &fakeEnv{snap: runSnap(), actRes: ok}
	_, err = k.Run(ctx, env, sendCfg(t, map[string]any{"text": "x{{ d2.ad.answer }}y"}), map[string]Value{"d2": nil})
	if err != nil || env.acts[0].Message.Text != "xy" {
		t.Fatalf("unexecuted decision %+v %v", env.acts, err)
	}

	dv := DecisionValue{Protocol: llmclient.ProtocolJev, Questions: []Question{{Name: "ad", Type: llmclient.TypeYesNo}},
		Answers: map[string]llmclient.Answer{"ad": {Yes: true, Probability: ptrF(0.91)}}}
	env = &fakeEnv{snap: runSnap(), actRes: ok}
	_, err = k.Run(ctx, env, sendCfg(t, map[string]any{"text": "{{ d1.ad.prob * 100 }}"}), map[string]Value{"d1": dv})
	if err != nil || env.acts[0].Message.Text != "91" {
		t.Fatalf("decision %+v %v", env.acts, err)
	}

	env = &fakeEnv{snap: runSnap(), actRes: actions.Result{Result: actions.ResultRateLimited, Reason: actions.ReasonRateLimited}}
	res, err = k.Run(ctx, env, sendCfg(t, map[string]any{"text": "hi"}), map[string]Value{})
	if err != nil || res.Port != PortOut || res.Step.Action.Result != actions.ResultRateLimited || res.Step.Action.MessageID != nil {
		t.Fatalf("rate limited %+v %v", res, err)
	}

	env = &fakeEnv{snap: runSnap(), actRes: actions.Result{Result: actions.ResultFailed, Reason: actions.ReasonEmptyContent}}
	res, err = k.Run(ctx, env, sendCfg(t, map[string]any{}), map[string]Value{})
	var ae *ActionError
	if !errors.As(err, &ae) || ae.Reason != actions.ReasonEmptyContent || res.Port != "" {
		t.Fatalf("failed %+v %v", res, err)
	}

	env = &fakeEnv{snap: runSnap(), actRes: ok}
	long := strings.Repeat("字", 1990)
	_, err = k.Run(ctx, env, sendCfg(t, map[string]any{"text": long}), map[string]Value{})
	if err != nil || env.acts[0].Message.Text != long {
		t.Fatalf("long %v", err)
	}
}
