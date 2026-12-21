package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/actions"
	"github.com/ordinary-yuyuko/rulegram/internal/material"
)

func TestActionKindPorts(t *testing.T) {
	for kind, data := range map[string]Port{
		KindDeleteMessage: {Name: "message", Kind: PortDataIn, Type: TypeMessage, Required: true},
		KindKick:          {Name: "participant", Kind: PortDataIn, Type: TypeParticipant, Required: true},
		KindBan:           {Name: "participant", Kind: PortDataIn, Type: TypeParticipant, Required: true},
		KindMute:          {Name: "participant", Kind: PortDataIn, Type: TypeParticipant, Required: true},

		KindApproveJoinRequest: {Name: "join_request", Kind: PortDataIn, Type: TypeJoinRequest, Required: true},
		KindDeclineJoinRequest: {Name: "join_request", Kind: PortDataIn, Type: TypeJoinRequest, Required: true},
	} {
		k := mustKind(t, kind)
		want := []Port{{Name: PortIn, Kind: PortExecIn, Required: true}, {Name: PortOut, Kind: PortExecOut}, data}
		if got := k.Ports(nil); !reflect.DeepEqual(got, want) {
			t.Errorf("%s ports %+v", kind, got)
		}
		if k.RefPrefix() != "a" || k.AcceptsNil() {
			t.Errorf("%s prefix %q acceptsNil %v", kind, k.RefPrefix(), k.AcceptsNil())
		}
		if _, ok := k.Shape(nil, ""); ok {
			t.Errorf("%s has a shape", kind)
		}
	}
}

func TestActionKindConfig(t *testing.T) {
	mute := mustKind(t, KindMute)
	for _, n := range []int{0, 3600, 31622400} {
		c, errs := mute.ParseConfig(json.RawMessage(`{"seconds":`+itoa(n)+`}`), nil)
		if len(errs) != 0 || c.(*MuteConfig).Seconds != n {
			t.Errorf("seconds %d: %+v %+v", n, c, errs)
		}
	}
	for _, raw := range []string{`{"seconds":-1}`, `{"seconds":31622401}`, `{"seconds":1.5}`} {
		_, errs := mute.ParseConfig(json.RawMessage(raw), nil)
		if !reflect.DeepEqual(errs, []FieldError{{Path: "seconds", Code: CodeOutOfRange}}) {
			t.Errorf("%s: %+v", raw, errs)
		}
	}
	if _, errs := mute.ParseConfig(json.RawMessage(`{}`), nil); !reflect.DeepEqual(errs, []FieldError{{Path: "seconds", Code: CodeRequired}}) {
		t.Errorf("missing seconds: %+v", errs)
	}
	if c, errs := mute.ParseConfig(json.RawMessage(`{"seconds":3600}`), nil); len(errs) != 0 || c.(*MuteConfig).Seconds != 3600 {
		t.Errorf("new value: %+v %+v", c, errs)
	}
	for _, kind := range []string{KindDeleteMessage, KindKick, KindBan, KindApproveJoinRequest, KindDeclineJoinRequest} {
		k := mustKind(t, kind)
		if _, errs := k.ParseConfig(json.RawMessage(`{}`), nil); len(errs) != 0 {
			t.Errorf("%s {}: %+v", kind, errs)
		}
		if _, errs := k.ParseConfig(json.RawMessage(`{"seconds":1}`), nil); !reflect.DeepEqual(errs, []FieldError{{Path: "seconds", Code: CodeUnknownValue}}) {
			t.Errorf("%s extra: %+v", kind, errs)
		}
		if _, errs := k.ParseConfig(json.RawMessage(`[]`), nil); !reflect.DeepEqual(errs, []FieldError{{Code: CodeNotObject}}) {
			t.Errorf("%s array: %+v", kind, errs)
		}
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestActionKindRun(t *testing.T) {
	ctx := context.Background()
	env := &fakeEnv{snap: runSnap(), actRes: actions.Result{Result: actions.ResultOK}}
	res, err := mustKind(t, KindDeleteMessage).Run(ctx, env, &ActionConfig{}, map[string]Value{"message": MessageValue{Message: env.snap.Message, Current: true}})
	id := 7
	if err != nil || res.Port != PortOut || !reflect.DeepEqual(res.Step.Action, &ActionTrace{Action: KindDeleteMessage, Result: actions.ResultOK, MessageID: &id}) {
		t.Fatalf("delete %+v %v", res, err)
	}
	if !reflect.DeepEqual(env.acts, []actions.Request{{Action: KindDeleteMessage, MessageID: 7}}) {
		t.Errorf("delete req %+v", env.acts)
	}

	env = &fakeEnv{snap: runSnap(), actRes: actions.Result{Result: actions.ResultOK, Effective: actions.ActionBan}}
	res, err = mustKind(t, KindMute).Run(ctx, env, &MuteConfig{Seconds: 3600}, map[string]Value{"participant": ParticipantValue{ID: -1007, Name: "News", IsChannel: true}})
	sec := 3600
	target := &actions.Target{ID: -1007, Name: "News", IsChannel: true}
	if err != nil || res.Port != PortOut || !reflect.DeepEqual(res.Step.Action, &ActionTrace{Action: KindMute, Result: actions.ResultOK, Effective: actions.ActionBan, Target: target, Seconds: &sec}) {
		t.Fatalf("mute %+v %v", res.Step.Action, err)
	}
	if !reflect.DeepEqual(env.acts, []actions.Request{{Action: KindMute, Target: target, Seconds: 3600}}) {
		t.Errorf("mute req %+v", env.acts)
	}

	env = &fakeEnv{snap: runSnap(), actRes: actions.Result{Result: actions.ResultFailed, Reason: "no_restrict_right", Raw: "Bad Request: not enough rights"}}
	res, err = mustKind(t, KindKick).Run(ctx, env, &ActionConfig{}, map[string]Value{"participant": ParticipantValue{ID: 9, Name: "Alice"}})
	var ae *ActionError
	if !errors.As(err, &ae) || ae.Reason != "no_restrict_right" || ae.Raw == "" || res.Port != "" {
		t.Fatalf("kick failed %+v %v", res, err)
	}
	if a := res.Step.Action; a == nil || a.Result != actions.ResultFailed || a.Reason != "no_restrict_right" || a.Target.ID != 9 {
		t.Errorf("kick trace %+v", a)
	}

	env = &fakeEnv{snap: runSnap(), actRes: actions.Result{Result: actions.ResultOK}}
	if _, err := mustKind(t, KindBan).Run(ctx, env, &ActionConfig{}, map[string]Value{"participant": ParticipantValue{ID: 9, Name: "Alice"}}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(env.acts, []actions.Request{{Action: KindBan, Target: &actions.Target{ID: 9, Name: "Alice"}}}) {
		t.Errorf("ban req %+v", env.acts)
	}
}

func TestJoinRequestActionRun(t *testing.T) {
	r := &material.JoinRequest{Applicant: material.Person{ID: 201, Name: "张三"}}
	for _, kind := range []string{KindApproveJoinRequest, KindDeclineJoinRequest} {
		env := &fakeEnv{snap: runSnap(), actRes: actions.Result{Result: actions.ResultOK}}
		res, err := mustKind(t, kind).Run(context.Background(), env, &ActionConfig{}, map[string]Value{"join_request": JoinRequestValue{JoinRequest: r}})
		target := &actions.Target{ID: 201, Name: "张三"}
		if err != nil || res.Port != PortOut || !reflect.DeepEqual(res.Step.Action, &ActionTrace{Action: kind, Result: actions.ResultOK, Target: target}) {
			t.Fatalf("%s %+v %v", kind, res.Step.Action, err)
		}
		if !reflect.DeepEqual(env.acts, []actions.Request{{Action: kind, Target: target}}) {
			t.Errorf("%s req %+v", kind, env.acts)
		}
	}
}

func TestActionTraceAttempts(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	attempts := []actions.Attempt{
		{StartedAt: at, Duration: time.Millisecond, Outcome: "telegram_rate_limited", RetryAfter: time.Second},
		{StartedAt: at, Duration: time.Millisecond, Outcome: "ok"},
	}
	env := &fakeEnv{snap: runSnap(), actRes: actions.Result{Result: actions.ResultOK, Attempts: attempts}}
	res, err := mustKind(t, KindBan).Run(ctx, env, &ActionConfig{}, map[string]Value{"participant": ParticipantValue{ID: 9, Name: "Alice"}})
	if err != nil || !reflect.DeepEqual(res.Step.Action.Attempts, attempts) {
		t.Fatalf("ban %+v %v", res.Step.Action, err)
	}
	failed := append([]actions.Attempt(nil), attempts[0], attempts[0], attempts[0])
	failed[2].Stop = actions.StopRetriesExhausted
	env = &fakeEnv{snap: runSnap(), actRes: actions.Result{Result: actions.ResultFailed, Reason: "telegram_rate_limited", Attempts: failed}}
	res, err = mustKind(t, KindKick).Run(ctx, env, &ActionConfig{}, map[string]Value{"participant": ParticipantValue{ID: 9, Name: "Alice"}})
	if err == nil || !reflect.DeepEqual(res.Step.Action.Attempts, failed) {
		t.Fatalf("kick %+v %v", res.Step.Action, err)
	}
	env = &fakeEnv{snap: runSnap(), actRes: actions.Result{Result: actions.ResultOK, SentMessageID: 1, Attempts: attempts}}
	res, err = mustKind(t, KindSendMessage).Run(ctx, env, sendCfg(t, map[string]any{"text": "hi"}), map[string]Value{})
	if err != nil || !reflect.DeepEqual(res.Step.Action.Attempts, attempts) {
		t.Fatalf("send %+v %v", res.Step.Action, err)
	}
	recipients := []actions.RecipientResult{
		{Recipient: actions.Recipient{TgID: 5001}, Result: actions.ResultOK, Attempts: attempts},
		{Recipient: actions.Recipient{TgID: 5002}, Result: actions.ResultOK, Attempts: attempts[1:]},
	}
	env = &fakeEnv{snap: runSnap(), actRes: actions.Result{Result: actions.ResultOK, Recipients: recipients},
		admins: []Admin{{TgID: 5001, Type: "owner"}, {TgID: 5002, Type: "administrator"}}}
	res, err = mustKind(t, KindDMAdmins).Run(ctx, env, dmCfg(t, map[string]any{"to": "admins"}), map[string]Value{})
	if err != nil || !reflect.DeepEqual(res.Step.Action.Recipients, recipients) || res.Step.Action.Attempts != nil {
		t.Fatalf("dm %+v %v", res.Step.Action, err)
	}
}
