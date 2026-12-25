package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/material"
)

func dmCfg(t *testing.T, cfg map[string]any) *DMAdminsConfig {
	t.Helper()
	c, errs := parseDM(cfg)
	if len(errs) > 0 {
		t.Fatalf("ParseConfig(%v) errs %+v", cfg, errs)
	}
	return c.(*DMAdminsConfig)
}

func parseDM(cfg map[string]any) (Config, []FieldError) {
	base := map[string]any{"to": "owner", "selected": []any{}, "text": ""}
	for k, v := range cfg {
		base[k] = v
	}
	raw, _ := json.Marshal(base)
	k, _ := Get(KindDMAdmins)
	return k.ParseConfig(raw, condSrc())
}

func TestDMAdminsConfig(t *testing.T) {
	c, errs := mustKind(t, KindDMAdmins).ParseConfig(json.RawMessage(`{"to": "owner", "selected": [], "text": ""}`), condSrc())
	if len(errs) != 0 || !reflect.DeepEqual(c, &DMAdminsConfig{To: "owner", Selected: []int64{}, SrcRef: "src", src: refSource{Ref: "src", Event: EventMessage}}) {
		t.Fatalf("new value %+v %+v", c, errs)
	}
	dc := dmCfg(t, map[string]any{"to": "selected", "selected": []any{5001, 5002}, "text": "{{ src.sender.name }} 发了一条可疑消息"})
	if dc.To != DMToSelected || !reflect.DeepEqual(dc.Selected, []int64{5001, 5002}) || len(dc.Refs) != 1 || dc.Refs[0].Port != "src.sender" {
		t.Fatalf("full %+v", dc)
	}
	many := make([]any, MaxDMRecipients+1)
	for i := range many {
		many[i] = i + 1
	}
	for _, tc := range []struct {
		name string
		cfg  map[string]any
		want []FieldError
	}{
		{"unknown to", map[string]any{"to": "everyone"}, []FieldError{{Path: "to", Code: CodeUnknownValue}}},
		{"selected empty", map[string]any{"to": "selected"}, []FieldError{{Path: "selected", Code: CodeRequired}}},
		{"too many", map[string]any{"to": "selected", "selected": many}, []FieldError{{Path: "selected", Code: CodeTooMany}}},
		{"duplicate", map[string]any{"to": "selected", "selected": []any{1, 1}}, []FieldError{{Path: "selected/1", Code: CodeDuplicate}}},
		{"not applicable", map[string]any{"to": "owner", "selected": []any{1}}, []FieldError{{Path: "selected", Code: CodeNotApplicable}}},
		{"admins not applicable", map[string]any{"to": "admins", "selected": []any{1}}, []FieldError{{Path: "selected", Code: CodeNotApplicable}}},
	} {
		if _, errs := parseDM(tc.cfg); !reflect.DeepEqual(errs, tc.want) {
			t.Errorf("%s: %+v", tc.name, errs)
		}
	}
	if _, errs := mustKind(t, KindDMAdmins).ParseConfig(json.RawMessage(`{}`), condSrc()); len(errs) != 3 {
		t.Errorf("missing fields %+v", errs)
	}
}

func TestDMAdminsPorts(t *testing.T) {
	k := mustKind(t, KindDMAdmins)
	if k.RefPrefix() != "a" || !k.AcceptsNil() {
		t.Fatal("prefix / acceptsNil")
	}
	c := dmCfg(t, map[string]any{"text": "{{ d1.ad.answer }} {{ src.sender.name }}"})
	want := []Port{
		{Name: PortIn, Kind: PortExecIn, Required: true},
		{Name: PortOut, Kind: PortExecOut},
		{Name: "@about", Kind: PortDataIn, Type: TypeEvent},
		{Name: "d1", Kind: PortDataIn, Type: TypeRef, Required: true},
		{Name: "src.sender", Kind: PortDataIn, Type: TypeRef, Required: true},
	}
	if got := k.Ports(c); !reflect.DeepEqual(got, want) {
		t.Fatalf("ports %+v", got)
	}
	if got := c.RefTexts(); !reflect.DeepEqual(got, []RefText{{Field: "text", Text: c.Text, Template: true}}) {
		t.Errorf("RefTexts %+v", got)
	}
	var _ RefConfig = c
}

func TestDMAdminsRun(t *testing.T) {
	ctx := context.Background()
	k := mustKind(t, KindDMAdmins)
	admins := []Admin{
		{TgID: 5002, Name: "管理", Type: "administrator", Language: "en"},
		{TgID: 5001, Name: "群主", Type: "owner"},
	}
	ok := actions.Result{Result: actions.ResultOK, Recipients: []actions.RecipientResult{{Recipient: actions.Recipient{TgID: 5001, Name: "群主"}, Result: actions.ResultOK}}}
	sender := ParticipantValue{ID: 9, Name: "Alice"}

	env := &fakeEnv{snap: runSnap(), actRes: ok, admins: admins, recordURL: "https://x/groups/42/records/by-trace/task-1-5"}
	msg := MessageValue{Message: env.snap.Message, Current: true}
	res, err := k.Run(ctx, env, dmCfg(t, map[string]any{"text": "{{ src.sender.name }} 可疑"}), map[string]Value{"src.sender": sender, PortAbout: msg})
	if err != nil || res.Port != PortOut || len(env.acts) != 1 {
		t.Fatalf("run %+v %v", res, err)
	}
	dm := env.acts[0].DM
	if env.acts[0].Action != KindDMAdmins || dm.Text != "Alice 可疑" || dm.AboutURL != material.MessageLink(env.snap.Chat, 7) || dm.AboutURL == "" ||
		dm.AboutDeleted || dm.RecordURL != env.recordURL || !reflect.DeepEqual(dm.Recipients, []actions.Recipient{{TgID: 5001, Name: "群主"}}) {
		t.Fatalf("dm %+v", dm)
	}
	if tr := res.Step.Action; tr.Text != "Alice 可疑" || !reflect.DeepEqual(tr.Recipients, ok.Recipients) || tr.Result != actions.ResultOK {
		t.Fatalf("trace %+v", tr)
	}

	env = &fakeEnv{snap: runSnap(), actRes: ok, admins: admins}
	_, _ = k.Run(ctx, env, dmCfg(t, map[string]any{"to": "admins"}), map[string]Value{})
	if got := env.acts[0].DM; len(got.Recipients) != 2 || got.Recipients[0].Language != "en" || got.AboutURL != "" || got.RecordURL != "" {
		t.Fatalf("admins %+v", got)
	}

	env = &fakeEnv{snap: runSnap(), actRes: ok, admins: admins, deleted: map[int]bool{7: true}}
	_, _ = k.Run(ctx, env, dmCfg(t, map[string]any{"to": "selected", "selected": []any{777, 5002}}), map[string]Value{PortAbout: msg})
	if got := env.acts[0].DM; !reflect.DeepEqual(got.Recipients, []actions.Recipient{{TgID: 5002, Name: "管理", Language: "en"}}) || !got.AboutDeleted || got.AboutURL != "" {
		t.Fatalf("selected %+v", got)
	}

	basic := runSnap()
	basic.Chat = material.Chat{ID: -5, Type: "group"}
	env = &fakeEnv{snap: basic, actRes: ok, admins: admins}
	_, _ = k.Run(ctx, env, dmCfg(t, nil), map[string]Value{PortAbout: MessageValue{Message: basic.Message}})
	if got := env.acts[0].DM; got.AboutURL != "" || got.AboutDeleted {
		t.Fatalf("basic group %+v", got)
	}

	for name, v := range map[string]Value{"join": JoinValue{Join: &material.Join{}}, "nil": nil} {
		env = &fakeEnv{snap: runSnap(), actRes: ok, admins: admins}
		_, _ = k.Run(ctx, env, dmCfg(t, nil), map[string]Value{PortAbout: v})
		if got := env.acts[0].DM; got.AboutURL != "" || got.AboutDeleted {
			t.Fatalf("%s %+v", name, got)
		}
	}

	env = &fakeEnv{snap: runSnap(), actRes: actions.Result{Result: actions.ResultFailed, Reason: actions.ReasonNoRecipient}, admins: admins}
	res, err = k.Run(ctx, env, dmCfg(t, map[string]any{"to": "selected", "selected": []any{777}}), map[string]Value{})
	var ae *ActionError
	if !errors.As(err, &ae) || ae.Reason != actions.ReasonNoRecipient || res.Port != "" || len(env.acts[0].DM.Recipients) != 0 ||
		res.Step.Action.Recipients == nil {
		t.Fatalf("no recipient %+v %v", res, err)
	}

	env = &fakeEnv{snap: runSnap(), actRes: ok, admins: admins}
	res, err = k.Run(ctx, env, dmCfg(t, map[string]any{"text": "{{ 1 / 0 }}"}), map[string]Value{})
	var ee *ExprError
	if !errors.As(err, &ee) || len(env.acts) != 0 || res.Step.Action.Error == nil {
		t.Fatalf("expr error %+v %v", res, err)
	}
}
