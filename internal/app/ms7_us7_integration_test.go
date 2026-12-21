//go:build integration

package app_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/runner"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func m7US7(t *testing.T) {
	t.Run("UTC", m7US7Main)
	t.Run("Asia/Shanghai", m7US7Shanghai)
}

func (e *plEnv) m7Usage(t *testing.T, c *http.Client, path string, kv ...string) usageJSON {
	t.Helper()
	d := time.Now().UTC().Format(time.DateOnly)
	return e.gcEnv.usage(t, c, path+usageQ(append([]string{"from", d, "to", d}, kv...)...))
}

func (e *plEnv) m7QuotaFailures(t *testing.T, c *http.Client) quotaFailuresJSON {
	t.Helper()
	r := e.call(t, c, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/quota-failures", nil)
	r.want(t, "listQuotaFailures", http.StatusOK)
	m7NoLeak(t, r.body)
	var l quotaFailuresJSON
	mustJSON(t, r.body, &l)
	return l
}

func m7US7Main(t *testing.T) {
	e, _ := m7US5Start(t, -1007701, "")
	groupUsage := "/api/groups/" + gcIDs(e.gid) + "/usage"
	b := e.m7NewBP(t, e.jevChain("", plSource(false, false, false)))
	q := e.m7JevQuota(t, b, "U1")

	t.Run("1 用量按请求数：重试 2 次是 3 个请求，试跑和没 token 数的单独算", func(t *testing.T) {
		e.up.Script(m7Fail(503, nil), m7Fail(503, nil))
		if st := q.run(t, "retry twice"); st.Error != nil || len(st.Decision.Attempts) != 3 {
			t.Fatalf("step %+v", st)
		}
		e.up.SetUsage(false, "")
		q.ok(t, 1)
		e.up.SetUsage(true, "")
		dry := e.m55Blueprint(t, "message")
		resp := e.m55Dry(t, e.owner, dry, q.graph(), m55FormMsg("dry", ""), nil)
		m7WithinTaskTimeout(t, resp.ok(t, "dry run"), "d1", m7DefaultTaskTimeout)
		m7NoLeak(t, resp.body)
		e.m7OwnerNoLeak(t)
		u := e.m7Usage(t, e.owner, groupUsage)
		var bp, dr bool
		for _, r := range u.Rows {
			if r.LLMUpstream.ID != q.id || r.LLMUpstream.Kind != store.LLMUpstreamKindPlatform {
				continue
			}
			switch r.Source {
			case "blueprint":
				bp = r.Requests == 4 && r.OK == 2 && r.NoTokenRequests == 1 && r.InputTokens > 0
			case "dry_run":
				dr = r.Requests == 1 && r.OK == 1
			}
		}
		if !bp || !dr {
			t.Fatalf("rows %+v", u.Rows)
		}
	})

	other := e.addGroup(t, -1007711, models.ChatTypeSupergroup, groupOwnerID, groupAdminID)
	e.m7InGroup(other, -1007711, func() {
		oq := &m7QuotaBP{e: e, id: q.id, preset: q.preset}
		oq.b = e.m7NewBP(t, oq.graph())
		oq.ok(t, 1)
		e.setEnabled(t, oq.b.id, false)
	})

	t.Run("2 Root 的用量按群、按 LLM上游筛", func(t *testing.T) {
		u := e.m7Usage(t, e.root, "/api/root/usage")
		groups := map[int64]bool{}
		for _, r := range u.Rows {
			groups[r.GroupID] = true
		}
		if !groups[e.gid] || !groups[other] {
			t.Fatalf("root rows %+v", u.Rows)
		}
		u = e.m7Usage(t, e.root, "/api/root/usage", "group_id", gcIDs(other))
		if len(u.Rows) != 1 || u.Rows[0].GroupID != other || len(u.Groups) != 1 {
			t.Fatalf("by group %+v", u)
		}
		u = e.m7Usage(t, e.root, "/api/root/usage", "llm_upstream_kind", "platform", "llm_upstream_id", gcIDs(q.id))
		for _, r := range u.Rows {
			if r.LLMUpstream.ID != q.id {
				t.Fatalf("by upstream %+v", u.Rows)
			}
		}
		if len(u.LLMUpstreams) != 1 || u.LLMUpstreams[0].Name != "U1" {
			t.Fatalf("lookup %+v", u.LLMUpstreams)
		}
	})

	t.Run("3 群LLM上游页的额度块", func(t *testing.T) {
		unl, _ := e.platform(t, "U3u", "jev", e.up.JevURL(), "jev-latest")
		exUnl, _ := e.platform(t, "U3x", "jev", e.up.JevURL(), "jev-latest")
		exNum, _ := e.platform(t, "U3n", "jev", e.up.JevURL(), "jev-latest")
		mixed, _ := e.platform(t, "U3m", "jev", e.up.JevURL(), "jev-latest")
		e.m7Quota(t, q.id, "calls", "week", 100)
		e.m7Quota(t, exUnl, "calls", "week", 918277)
		e.m7GroupQuota(t, exUnl, e.gid, nil, nil, nil)
		e.m7GroupQuota(t, exNum, e.gid, "calls", "week", 7)
		e.m7Quota(t, mixed, "calls", "week", 918278)
		e.m7GroupQuota(t, mixed, e.gid, "tokens", "month", 5000)
		e.m7OwnerNoLeak(t, "918277", "918278")
		_, raw := e.gcEnv.list(t, e.owner, e.gid)
		qb := quotaBlocks(t, raw)
		if b := qb[q.id]; b == nil || b.Unit != "calls" || b.Period != "week" || b.limit() != 100 || b.Used != 3 || b.NoTokenRequests != 1 || b.ResetAt.IsZero() {
			t.Fatalf("default block %+v", b)
		}
		if qb[unl] != nil || qb[exUnl] != nil {
			t.Fatalf("unlimited %+v %+v", qb[unl], qb[exUnl])
		}
		if b := qb[exNum]; b == nil || b.Unit != "calls" || b.limit() != 7 || b.Used != 0 {
			t.Fatalf("exception block %+v", b)
		}
		if b := qb[mixed]; b == nil || b.Unit != "tokens" || b.Period != "month" || b.Limit != nil || b.InputTokens == nil || b.InputTokens.Limit != 5000 || b.CacheTokens.Limit != -1 {
			t.Fatalf("mixed block %+v", b)
		}
	})

	t.Run("4 群的用量页：只有自己群，平台和群自带都有，删掉的群自带LLM上游不在对照表里", func(t *testing.T) {
		r := e.call(t, e.owner, http.MethodPost, gcPath(e.gid), map[string]any{"template_id": e.tpl, "name": "own-u", "key": gcKey1})
		r.want(t, "create group LLM upstream", http.StatusCreated)
		gl := gcID(t, r.body)
		b.save(t, e, plGraph(plSource(false, false, false), decisionNode("d1", "金钱", gl), plRecord("")))
		e.push(models.Message{Text: "own"})
		m7WithinTaskTimeout(t, b.next(t, e, 1)[0], "d1", m7DefaultTaskTimeout)
		e.WaitIdle(t)
		e.m7OwnerNoLeak(t)
		u := e.m7Usage(t, e.owner, groupUsage, "group_id", gcIDs(other))
		var own, plat bool
		for _, r := range u.Rows {
			if r.GroupID != e.gid {
				t.Fatalf("foreign row %+v", r)
			}
			own = own || r.LLMUpstream.Kind == store.LLMUpstreamKindGroup && r.LLMUpstream.ID == gl
			plat = plat || r.LLMUpstream.Kind == store.LLMUpstreamKindPlatform
		}
		if !own || !plat {
			t.Fatalf("rows %+v", u.Rows)
		}
		b.save(t, e, q.graph())
		e.call(t, e.owner, http.MethodDelete, gcPath(e.gid, gcIDs(gl)), nil).want(t, "delete group LLM upstream", http.StatusNoContent)
		u = e.m7Usage(t, e.owner, groupUsage)
		found := false
		for _, r := range u.Rows {
			found = found || r.LLMUpstream.Kind == store.LLMUpstreamKindGroup && r.LLMUpstream.ID == gl
		}
		for _, l := range u.LLMUpstreams {
			if l.Kind == store.LLMUpstreamKindGroup && l.ID == gl {
				t.Fatalf("deleted upstream in lookup %+v", u.LLMUpstreams)
			}
		}
		if !found {
			t.Fatalf("deleted upstream's rows gone %+v", u.Rows)
		}
	})

	t.Run("5 群这边不泄露", func(t *testing.T) {
		e.m7Quota(t, q.id, "calls", "week", 928374650192)
		e.m7GroupQuota(t, q.id, e.gid, "calls", "week", 837465019283)
		e.m7GroupQuota(t, q.id, other, "tokens", "month", 746501928374)
		_, raw := e.gcEnv.list(t, e.owner, e.gid)
		m7NoLeak(t, raw, "928374650192", "746501928374")
		r := e.call(t, e.owner, http.MethodGet, groupUsage+usageQ("from", time.Now().UTC().Format(time.DateOnly), "to", time.Now().UTC().Format(time.DateOnly)), nil)
		r.want(t, "group usage", http.StatusOK)
		m7NoLeak(t, r.body, "928374650192", "837465019283", "746501928374")
		e.m7OwnerNoLeak(t, "928374650192", "746501928374")
		e.call(t, e.root, http.MethodDelete, "/api/root/llm-upstreams/"+gcIDs(q.id)+"/group-quotas/"+gcIDs(e.gid), nil).want(t, "drop exception", http.StatusNoContent)
	})

	t.Run("6 额度用完后蓝图页有提示，试跑不产生", func(t *testing.T) {
		did, dpreset := e.platform(t, "U6d", "jev", e.up.JevURL(), "jev-latest")
		dq := &m7QuotaBP{e: e, id: did, preset: dpreset}
		e.m7Quota(t, dq.id, "calls", "week", 0)
		dry := e.m55Blueprint(t, "message")
		resp := e.m55Dry(t, e.owner, dry, dq.graph(), m55FormMsg("dry", ""), nil)
		tr := resp.ok(t, "dry run over quota")
		m7NoLeak(t, resp.body)
		if st := m5Step(t, tr, "d1"); st.Error == nil || st.Error.Category != runner.CategoryQuota {
			t.Fatalf("dry run step %+v", st)
		}
		m7WithinTaskTimeout(t, tr, "d1", m7DefaultTaskTimeout)
		if l := e.m7QuotaFailures(t, e.owner); len(l.Items) != 0 {
			t.Fatalf("dry run left a mark %+v", l.Items)
		}

		e.m7Quota(t, q.id, "calls", "week", 1)
		st := q.exhausted(t, time.Time{})
		l := e.m7QuotaFailures(t, e.admin)
		if len(l.Items) != 1 {
			t.Fatalf("items %+v", l.Items)
		}
		it := l.Items[0]
		if it.BlueprintID != b.id || it.BlueprintName == "" || it.NodeID != "d1" || it.NodeName != "金钱" || it.LLMUpstream.ID != q.id ||
			it.LLMUpstream.Name != "U1" || !it.ResetAt.Equal(*st.Decision.QuotaResetAt) {
			t.Fatalf("item %+v", it)
		}
		e.call(t, e.plain, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/quota-failures", nil).want(t, "plain member", http.StatusNotFound)
		e.m7Quota(t, q.id, nil, nil, nil)
	})

	t.Run("7 超过 92 天被拒", func(t *testing.T) {
		now := time.Now().UTC()
		path := groupUsage + usageQ("from", now.AddDate(0, 0, -92).Format(time.DateOnly), "to", now.Format(time.DateOnly))
		e.call(t, e.owner, http.MethodGet, path, nil).want(t, "93 days", http.StatusUnprocessableEntity)
	})

	t.Run("9 群管理员能看，普通成员不能看", func(t *testing.T) {
		e.m7Usage(t, e.admin, groupUsage)
		e.call(t, e.plain, http.MethodGet, groupUsage+usageQ("from", "2026-12-01", "to", "2026-12-01"), nil).want(t, "plain member", http.StatusNotFound)
		e.call(t, e.admin, http.MethodGet, "/api/root/usage"+usageQ("from", "2026-12-01", "to", "2026-12-01"), nil).want(t, "admin root usage", http.StatusNotFound)
	})
}

func m7US7Shanghai(t *testing.T) {
	e, _ := m7US5Start(t, -1007702, "Asia/Shanghai")
	id, _ := e.platform(t, "SH", "jev", e.up.JevURL(), "jev-latest")
	for _, at := range []time.Time{time.Date(2026, 12, 19, 15, 59, 0, 0, time.UTC), time.Date(2026, 12, 19, 16, 0, 0, 0, time.UTC)} {
		r := store.UsageRecord{At: at, GroupID: e.gid, LLMUpstreamKind: store.LLMUpstreamKindPlatform, LLMUpstreamID: id, RequestedModel: "m", KeyType: "platform", Outcome: store.OutcomeOK, Source: "blueprint"}
		if err := store.InsertUsageRecord(context.Background(), e.DB, &r); err != nil {
			t.Fatal(err)
		}
	}
	u := e.gcEnv.usage(t, e.owner, "/api/groups/"+gcIDs(e.gid)+"/usage"+usageQ("from", "2026-12-19", "to", "2026-12-20"))
	if u.Timezone != "Asia/Shanghai" || len(u.Rows) != 2 || u.Rows[0].Day != "2026-12-19" || u.Rows[1].Day != "2026-12-20" {
		t.Fatalf("usage %+v", u)
	}
}
