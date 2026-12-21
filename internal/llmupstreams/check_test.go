package llmupstreams

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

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
		{"platform ok", pf(okP), ModelChoice{PresetID: okPreset}, NodeCheck{true, true, "", llmclient.ProtocolOpenAI, false}},
		{"group ok", gr(gc.ID), ModelChoice{ModelID: "m"}, NodeCheck{true, true, "", llmclient.ProtocolOpenAI, false}},
		{"disabled", pf(disP), ModelChoice{PresetID: disPreset}, NodeCheck{true, true, ReasonLLMUpstreamDisabled, llmclient.ProtocolOpenAI, false}},
		{"no key", pf(noKeyP), ModelChoice{PresetID: noKeyPreset}, NodeCheck{true, true, ReasonNoKey, llmclient.ProtocolOpenAI, false}},
		{"no models", pf(noModelsP), ModelChoice{PresetID: 0}, NodeCheck{true, true, ReasonNoModels, llmclient.ProtocolOpenAI, false}},
		{"template disabled", gr(gcOff.ID), ModelChoice{ModelID: "m"}, NodeCheck{true, true, ReasonTemplateDisabled, llmclient.ProtocolOpenAI, false}},
		{"params invalid", gr(gc.ID), ModelChoice{ModelID: "m", ExtraParams: json.RawMessage(`[1]`)}, NodeCheck{true, true, ReasonParamsInvalid, llmclient.ProtocolOpenAI, false}},
		{"params protected", gr(gc.ID), ModelChoice{ModelID: "m", ExtraParams: json.RawMessage(`{"tools":[]}`)}, NodeCheck{true, true, ReasonParamsProtected, llmclient.ProtocolOpenAI, false}},
		{"params not in preset", pf(okP), ModelChoice{PresetID: okPreset, ExtraParams: json.RawMessage(`{"temperature":1}`)}, NodeCheck{true, true, ReasonParamsNotInPreset, llmclient.ProtocolOpenAI, false}},
		{"platform missing", pf(999999), ModelChoice{PresetID: okPreset}, NodeCheck{}},
		{"group missing", gr(999999), ModelChoice{ModelID: "m"}, NodeCheck{}},
		{"other group's", gr(foreign.ID), ModelChoice{ModelID: "m"}, NodeCheck{}},
		{"preset missing", pf(okP), ModelChoice{PresetID: 999999}, NodeCheck{true, false, "", llmclient.ProtocolOpenAI, false}},
		{"preset of another upstream", pf(okP), ModelChoice{PresetID: disPreset}, NodeCheck{true, false, "", llmclient.ProtocolOpenAI, false}},
		{"preset missing and disabled", pf(disP), ModelChoice{PresetID: 999999}, NodeCheck{true, false, ReasonLLMUpstreamDisabled, llmclient.ProtocolOpenAI, false}},
	}
	for _, c := range cases {
		got, err := e.svc.Check(ctx, gid, c.ref, c.m)
		if err != nil || got != c.want {
			t.Errorf("%s: got %+v %v, want %+v", c.name, got, err, c.want)
		}
	}
}

func TestCheckAllowImages(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	tid := e.template(t, "t", e.fake.OpenAIURL())
	for _, allow := range []bool{true, false} {
		cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
		if err := e.db.Model(&store.LLMUpstream{}).Where("id = ?", cid).Update("allow_images", allow).Error; err != nil {
			t.Fatal(err)
		}
		got, err := e.svc.Check(ctx, gid, LLMUpstreamRef{Kind: store.LLMUpstreamKindPlatform, ID: cid}, ModelChoice{PresetID: pid})
		if err != nil || got.AllowImages != allow {
			t.Errorf("platform allow=%v: %+v %v", allow, got, err)
		}
		gc, err := e.svc.CreateGroupLLMUpstream(ctx, 1, gid, CreateGroupLLMUpstreamInput{TemplateID: tid, Name: fmt.Sprintf("g%v", allow), Key: fakellm.Key, AllowImages: allow})
		if err != nil || gc.AllowImages != allow {
			t.Fatalf("create group allow=%v: %+v %v", allow, gc, err)
		}
		got, err = e.svc.Check(ctx, gid, LLMUpstreamRef{Kind: store.LLMUpstreamKindGroup, ID: gc.ID}, ModelChoice{ModelID: "m"})
		if err != nil || got.AllowImages != allow {
			t.Errorf("group allow=%v: %+v %v", allow, got, err)
		}
		ok, err := e.svc.AcceptsImages(ctx, gid, LLMUpstreamRef{Kind: store.LLMUpstreamKindGroup, ID: gc.ID})
		if err != nil || ok != allow {
			t.Errorf("AcceptsImages group allow=%v: %v %v", allow, ok, err)
		}
	}
}

func TestAcceptsImagesUnavailable(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	cid, _ := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	if err := e.db.Model(&store.LLMUpstream{}).Where("id = ?", cid).Updates(map[string]any{"allow_images": true, "enabled": false}).Error; err != nil {
		t.Fatal(err)
	}
	for _, ref := range []LLMUpstreamRef{{Kind: store.LLMUpstreamKindPlatform, ID: cid}, {Kind: store.LLMUpstreamKindPlatform, ID: 999999}, {Kind: store.LLMUpstreamKindGroup, ID: 999999}} {
		ok, err := e.svc.AcceptsImages(ctx, gid, ref)
		if err != nil || ok {
			t.Errorf("%+v: %v %v", ref, ok, err)
		}
	}
}

func (e *tplEnv) setException(t *testing.T, cid, gid int64, unit, period *string, limit *int64) {
	t.Helper()
	q := store.LLMUpstreamGroupQuota{LLMUpstreamID: cid, GroupID: gid, QuotaUnit: unit, QuotaPeriod: period, QuotaLimit: limit, UpdatedBy: 1, UpdatedAt: time.Now()}
	if err := store.UpsertGroupQuota(context.Background(), e.db, &q); err != nil {
		t.Fatal(err)
	}
}

func TestCheckQuotaZero(t *testing.T) {
	ctx := context.Background()
	e := invSetup(t)
	gid := e.group(t, -100)
	other := e.group(t, -200)
	cid, pid := e.platform(t, store.ProtocolOpenAI, e.fake.OpenAIURL(), fakellm.Key)
	if err := e.db.Model(&store.LLMUpstream{}).Where("id = ?", cid).Update("allow_images", true).Error; err != nil {
		t.Fatal(err)
	}
	e.setException(t, cid, gid, nil, nil, ptr[int64](0))
	ref := LLMUpstreamRef{Kind: store.LLMUpstreamKindPlatform, ID: cid}

	c, err := e.svc.check(ctx, gid, ref, ModelChoice{PresetID: pid})
	if err != nil || c.usable || c.rej == nil || c.rej.Reason != ReasonQuotaZero {
		t.Fatalf("check: %+v %v", c, err)
	}
	got, err := e.svc.Check(ctx, gid, ref, ModelChoice{PresetID: pid})
	if err != nil || got != (NodeCheck{true, true, ReasonQuotaZero, llmclient.ProtocolOpenAI, true}) {
		t.Fatalf("Check: %+v %v", got, err)
	}
	if ok, err := e.svc.AcceptsImages(ctx, gid, ref); err != nil || ok {
		t.Fatalf("AcceptsImages: %v %v", ok, err)
	}
	got, err = e.svc.Check(ctx, other, ref, ModelChoice{PresetID: pid})
	if err != nil || got.Reason != "" {
		t.Fatalf("other group: %+v %v", got, err)
	}
	if ok, err := e.svc.AcceptsImages(ctx, other, ref); err != nil || !ok {
		t.Fatalf("AcceptsImages other: %v %v", ok, err)
	}
	_, err = e.svc.Invoke(ctx, platformReq(gid, cid, pid))
	var rej *Rejection
	if !errors.As(err, &rej) || rej.Reason != ReasonQuotaZero || e.decisions() != 0 || len(e.usage(t)) != 0 {
		t.Fatalf("invoke: %v", err)
	}
}
