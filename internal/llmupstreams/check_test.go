package llmupstreams

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
)

func TestCheck(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	other := e.group(t, -200)
	platform := func(mut func(id int64)) (int64, int64) {
		cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
		if mut != nil {
			mut(cid)
		}
		return cid, pid
	}
	set := func(model any, id int64, col string, v any) {
		t.Helper()
		if err := e.db.Model(model).Where("id = ?", id).Update(col, v).Error; err != nil {
			t.Fatal(err)
		}
	}
	okP, okPreset := platform(nil)
	disP, disPreset := platform(func(id int64) { set(&store.LLMUpstream{}, id, "enabled", false) })
	noKeyP, noKeyPreset := platform(func(id int64) { set(&store.LLMUpstream{}, id, "key_ciphertext", nil) })
	noModelsP, _ := platform(func(id int64) {
		if err := e.db.Where("llm_upstream_id = ?", id).Delete(&store.LLMUpstreamPreset{}).Error; err != nil {
			t.Fatal(err)
		}
	})

	tid := e.template(t, "t", e.fake.OpenAIURL())
	gc, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "g", Key: fakellm.Key})
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := e.svc.CreateGroupLLMUpstream(ctx, 1, other, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: "g", Key: fakellm.Key})
	if err != nil {
		t.Fatal(err)
	}
	tid2 := e.template(t, "t2", e.fake.OpenAIURL())
	gcOff, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid2, Name: "g2", Key: fakellm.Key})
	if err != nil {
		t.Fatal(err)
	}
	set(&store.LLMUpstreamTemplate{}, tid2, "enabled", false)

	pf := func(id int64) LLMUpstreamRef { return LLMUpstreamRef{Kind: store.LLMUpstreamKindPlatform, ID: id} }
	gr := func(id int64) LLMUpstreamRef { return LLMUpstreamRef{Kind: store.LLMUpstreamKindGroup, ID: id} }
	cases := []struct {
		name string
		ref  LLMUpstreamRef
		m    ModelChoice
		want NodeCheck
	}{
		{"platform ok", pf(okP), ModelChoice{PresetID: okPreset}, NodeCheck{true, true, "", llmclient.ProtocolOpenAI}},
		{"group ok", gr(gc.ID), ModelChoice{ModelID: "m"}, NodeCheck{true, true, "", llmclient.ProtocolOpenAI}},
		{"disabled", pf(disP), ModelChoice{PresetID: disPreset}, NodeCheck{true, true, ReasonLLMUpstreamDisabled, llmclient.ProtocolOpenAI}},
		{"no key", pf(noKeyP), ModelChoice{PresetID: noKeyPreset}, NodeCheck{true, true, ReasonNoKey, llmclient.ProtocolOpenAI}},
		{"no models", pf(noModelsP), ModelChoice{PresetID: 0}, NodeCheck{true, true, ReasonNoModels, llmclient.ProtocolOpenAI}},
		{"template disabled", gr(gcOff.ID), ModelChoice{ModelID: "m"}, NodeCheck{true, true, ReasonTemplateDisabled, llmclient.ProtocolOpenAI}},
		{"params invalid", gr(gc.ID), ModelChoice{ModelID: "m", ExtraParams: json.RawMessage(`[1]`)}, NodeCheck{true, true, ReasonParamsInvalid, llmclient.ProtocolOpenAI}},
		{"params protected", gr(gc.ID), ModelChoice{ModelID: "m", ExtraParams: json.RawMessage(`{"tools":[]}`)}, NodeCheck{true, true, ReasonParamsProtected, llmclient.ProtocolOpenAI}},
		{"params not in preset", pf(okP), ModelChoice{PresetID: okPreset, ExtraParams: json.RawMessage(`{"temperature":1}`)}, NodeCheck{true, true, ReasonParamsNotInPreset, llmclient.ProtocolOpenAI}},
		{"platform missing", pf(999999), ModelChoice{PresetID: okPreset}, NodeCheck{}},
		{"group missing", gr(999999), ModelChoice{ModelID: "m"}, NodeCheck{}},
		{"other group's", gr(foreign.ID), ModelChoice{ModelID: "m"}, NodeCheck{}},
		{"preset missing", pf(okP), ModelChoice{PresetID: 999999}, NodeCheck{true, false, "", llmclient.ProtocolOpenAI}},
		{"preset of another upstream", pf(okP), ModelChoice{PresetID: disPreset}, NodeCheck{true, false, "", llmclient.ProtocolOpenAI}},
		{"preset missing and disabled", pf(disP), ModelChoice{PresetID: 999999}, NodeCheck{true, false, ReasonLLMUpstreamDisabled, llmclient.ProtocolOpenAI}},
	}
	for _, c := range cases {
		got, err := e.svc.Check(ctx, gid, c.ref, c.m)
		if err != nil || got != c.want {
			t.Errorf("%s: got %+v %v, want %+v", c.name, got, err, c.want)
		}
	}
}
