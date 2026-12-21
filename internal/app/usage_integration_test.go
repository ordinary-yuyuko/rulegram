//go:build integration

package app_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type usageJSON struct {
	Timezone string `json:"timezone"`
	Rows     []struct {
		Day         string `json:"day"`
		GroupID     int64  `json:"group_id"`
		LLMUpstream struct {
			Kind string `json:"kind"`
			ID   int64  `json:"id"`
		} `json:"llm_upstream"`
		QuotaUnit       *string `json:"quota_unit"`
		Source          string  `json:"source"`
		Requests        int64   `json:"requests"`
		OK              int64   `json:"ok"`
		InputTokens     int64   `json:"input_tokens"`
		OutputTokens    int64   `json:"output_tokens"`
		CacheTokens     int64   `json:"cache_tokens"`
		NoTokenRequests int64   `json:"no_token_requests"`
	} `json:"rows"`
	Groups []struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
	} `json:"groups"`
	LLMUpstreams []struct {
		Kind string `json:"kind"`
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"llm_upstreams"`
}

type quotaMeterJSON struct {
	Limit int64 `json:"limit"`
	Used  int64 `json:"used"`
}

func (b *quotaBlockJSON) limit() int64 {
	if b.Limit == nil {
		return -999
	}
	return *b.Limit
}

type quotaBlockJSON struct {
	Unit            string          `json:"unit"`
	Period          string          `json:"period"`
	Limit           *int64          `json:"limit"`
	Used            int64           `json:"used"`
	InputTokens     *quotaMeterJSON `json:"input_tokens"`
	OutputTokens    *quotaMeterJSON `json:"output_tokens"`
	CacheTokens     *quotaMeterJSON `json:"cache_tokens"`
	NoTokenRequests int64           `json:"no_token_requests"`
	ResetAt         time.Time       `json:"reset_at"`
}

type quotaFailuresJSON struct {
	Items []struct {
		BlueprintID   int64     `json:"blueprint_id"`
		BlueprintName string    `json:"blueprint_name"`
		At            time.Time `json:"at"`
		NodeID        string    `json:"node_id"`
		NodeName      string    `json:"node_name"`
		LLMUpstream   struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"llm_upstream"`
		ResetAt time.Time `json:"reset_at"`
	} `json:"items"`
}

func usageRow(t *testing.T, e *gcEnv, at time.Time, gid int64, kind string, id int64, outcome, source string, tokens bool) {
	t.Helper()
	r := store.UsageRecord{At: at.UTC(), GroupID: gid, LLMUpstreamKind: kind, LLMUpstreamID: id, RequestedModel: "m", KeyType: "platform",
		Outcome: outcome, Source: source}
	if tokens {
		n, c := int64(10), int64(3)
		r.InputTokens, r.OutputTokens, r.CacheTokens = &n, &n, &c
	}
	if err := store.InsertUsageRecord(context.Background(), e.DB, &r); err != nil {
		t.Fatal(err)
	}
}

func usageQ(kv ...string) string {
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return "?" + v.Encode()
}

func (e *gcEnv) usage(t *testing.T, c *http.Client, path string) usageJSON {
	t.Helper()
	r := e.call(t, c, http.MethodGet, path, nil)
	r.want(t, "usage "+path, http.StatusOK)
	var u usageJSON
	mustJSON(t, r.body, &u)
	return u
}

func quotaBlocks(t *testing.T, raw []byte) map[int64]*quotaBlockJSON {
	t.Helper()
	var l struct {
		PlatformLLMUpstreams []struct {
			ID    int64           `json:"id"`
			Quota *quotaBlockJSON `json:"quota"`
		} `json:"platform_llm_upstreams"`
	}
	mustJSON(t, raw, &l)
	out := map[int64]*quotaBlockJSON{}
	for _, p := range l.PlatformLLMUpstreams {
		out[p.ID] = p.Quota
	}
	return out
}

func TestUsageAPI(t *testing.T) {
	const chat = -1007701
	e := gcStart(t, chat)
	other := e.addGroup(t, chat-1, models.ChatTypeSupergroup, gcOtherOwner)
	otherOwner := browserFor(t, e.AppEnv, gcOtherOwner)
	anon := e.AppEnv.NewBrowser()
	p := e.platformLLMUpstream(t, "plat", true, 1)
	own := e.mustCreate(t, e.owner, e.gid, "own", gcKey1)
	today := time.Now().UTC()
	d := today.Format(time.DateOnly)
	plat, grp := store.LLMUpstreamKindPlatform, store.LLMUpstreamKindGroup
	usageRow(t, e, today, e.gid, plat, p, store.OutcomeOK, "blueprint", true)
	usageRow(t, e, today, e.gid, plat, p, "rate_limited", "blueprint", false)
	usageRow(t, e, today, e.gid, plat, p, store.OutcomeOK, "dry_run", false)
	usageRow(t, e, today, e.gid, grp, own, store.OutcomeOK, "blueprint", true)
	usageRow(t, e, today, e.gid, grp, 987654, store.OutcomeOK, "blueprint", true)
	usageRow(t, e, today, other, plat, p, store.OutcomeOK, "blueprint", true)

	rootPath := "/api/root/usage" + usageQ("from", d, "to", d)
	groupPath := "/api/groups/" + gcIDs(e.gid) + "/usage" + usageQ("from", d, "to", d)
	failPath := "/api/groups/" + gcIDs(e.gid) + "/quota-failures"

	t.Run("权限", func(t *testing.T) {
		for _, path := range []string{rootPath, groupPath, failPath} {
			e.call(t, anon, http.MethodGet, path, nil).want(t, "anon "+path, http.StatusUnauthorized)
		}
		e.call(t, e.owner, http.MethodGet, rootPath, nil).want(t, "owner root usage", http.StatusNotFound)
		e.call(t, e.root, http.MethodGet, rootPath, nil).want(t, "root usage", http.StatusOK)
		for _, c := range []*http.Client{e.owner, e.admin, e.root} {
			e.call(t, c, http.MethodGet, groupPath, nil).want(t, "group usage", http.StatusOK)
			e.call(t, c, http.MethodGet, failPath, nil).want(t, "quota failures", http.StatusOK)
		}
		for _, c := range []*http.Client{e.plain, otherOwner} {
			e.call(t, c, http.MethodGet, groupPath, nil).want(t, "outsider group usage", http.StatusNotFound)
			e.call(t, c, http.MethodGet, failPath, nil).want(t, "outsider quota failures", http.StatusNotFound)
		}
	})

	t.Run("参数", func(t *testing.T) {
		from := today.AddDate(0, 0, -92).Format(time.DateOnly)
		e.call(t, e.root, http.MethodGet, "/api/root/usage"+usageQ("from", today.AddDate(0, 0, -91).Format(time.DateOnly), "to", d), nil).want(t, "92 days", http.StatusOK)
		for _, q := range []string{
			usageQ("from", from, "to", d),
			usageQ("from", d, "to", today.AddDate(0, 0, -1).Format(time.DateOnly)),
			usageQ("from", "2026-13-01", "to", d),
			usageQ("from", d),
			usageQ("from", d, "to", d, "llm_upstream_kind", "platform"),
			usageQ("from", d, "to", d, "llm_upstream_id", "1"),
			usageQ("from", d, "to", d, "llm_upstream_kind", "bogus", "llm_upstream_id", "1"),
		} {
			e.call(t, e.root, http.MethodGet, "/api/root/usage"+q, nil).want(t, "root usage "+q, http.StatusUnprocessableEntity)
			e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/usage"+q, nil).want(t, "group usage "+q, http.StatusUnprocessableEntity)
		}
		r := e.call(t, e.root, http.MethodGet, "/api/root/usage"+usageQ("from", from, "to", d), nil)
		r.wantField(t, "93 days", "query.to", "out_of_range")
	})

	t.Run("用量", func(t *testing.T) {
		u := e.usage(t, e.root, rootPath)
		if u.Timezone != "UTC" || len(u.Rows) != 5 {
			t.Fatalf("root usage %+v", u)
		}
		u = e.usage(t, e.root, rootPath+"&group_id="+gcIDs(other))
		if len(u.Rows) != 1 || u.Rows[0].GroupID != other {
			t.Fatalf("root by group %+v", u)
		}
		u = e.usage(t, e.root, rootPath+"&llm_upstream_kind=group&llm_upstream_id="+gcIDs(own))
		if len(u.Rows) != 1 || u.Rows[0].LLMUpstream.ID != own {
			t.Fatalf("root by upstream %+v", u)
		}

		u = e.usage(t, e.owner, groupPath+"&group_id="+gcIDs(other))
		if u.Timezone != "UTC" || len(u.Rows) != 4 {
			t.Fatalf("group usage %+v", u)
		}
		var dry, gone bool
		for _, r := range u.Rows {
			if r.GroupID != e.gid {
				t.Fatalf("foreign row %+v", r)
			}
			if r.Source == "dry_run" {
				dry = r.Requests == 1 && r.NoTokenRequests == 1
			}
			if r.Source == "blueprint" && r.LLMUpstream.Kind == plat && r.LLMUpstream.ID == p && (r.InputTokens != 10 || r.OutputTokens != 10 || r.CacheTokens != 3) {
				t.Fatalf("token columns %+v", r)
			}
			if r.LLMUpstream.ID == 987654 {
				gone = true
			}
			if r.QuotaUnit != nil {
				t.Fatalf("quota_unit on unlimited %+v", r)
			}
		}
		if !dry || !gone {
			t.Fatalf("rows %+v", u.Rows)
		}
		if len(u.Groups) != 1 || len(u.LLMUpstreams) != 2 {
			t.Fatalf("lookup %+v %+v", u.Groups, u.LLMUpstreams)
		}
		for _, l := range u.LLMUpstreams {
			if l.ID == 987654 {
				t.Fatalf("deleted upstream in lookup %+v", l)
			}
		}
	})

	t.Run("额度块", func(t *testing.T) {
		unlimited := p
		dflt := e.platformLLMUpstream(t, "dflt", true, 1)
		exNum := e.platformLLMUpstream(t, "exnum", true, 1)
		exUnl := e.platformLLMUpstream(t, "exunl", true, 1)
		zeroDflt := e.platformLLMUpstream(t, "zerodflt", true, 1)
		setQ := func(id int64, q map[string]any) {
			e.call(t, e.root, http.MethodPatch, "/api/root/llm-upstreams/"+gcIDs(id), map[string]any{"quota": q}).want(t, "set default", http.StatusOK)
		}
		setEx := func(id, gid int64, q map[string]any) {
			e.call(t, e.root, http.MethodPut, "/api/root/llm-upstreams/"+gcIDs(id)+"/group-quotas/"+gcIDs(gid), q).want(t, "set exception", http.StatusOK)
		}
		setQ(dflt, rcQ("calls", "week", 813579246801))
		setEx(exNum, e.gid, rcQ("tokens", "month", 724681357902))
		setEx(exNum, other, rcQ("calls", "week", 635792468013))
		setQ(exUnl, rcQ("calls", "week", 5))
		setEx(exUnl, e.gid, rcQ(nil, nil, nil))
		setQ(zeroDflt, rcQ("calls", "week", 0))
		usageRow(t, e, today, e.gid, plat, dflt, store.OutcomeOK, "blueprint", false)
		usageRow(t, e, today, e.gid, plat, exNum, store.OutcomeOK, "blueprint", true)

		_, raw := e.list(t, e.owner, e.gid)
		qb := quotaBlocks(t, raw)
		if qb[unlimited] != nil || qb[exUnl] != nil {
			t.Fatalf("unlimited blocks %+v %+v", qb[unlimited], qb[exUnl])
		}
		if b := qb[dflt]; b == nil || b.Unit != "calls" || b.Period != "week" || b.limit() != 813579246801 || b.Used != 1 || b.NoTokenRequests != 1 || b.ResetAt.IsZero() {
			t.Fatalf("default block %+v", b)
		}
		if b := qb[exNum]; b == nil || b.Unit != "tokens" || b.Period != "month" || b.Limit != nil || b.Used != 1 ||
			*b.InputTokens != (quotaMeterJSON{724681357902, 10}) || *b.OutputTokens != (quotaMeterJSON{724681357902, 10}) || *b.CacheTokens != (quotaMeterJSON{-1, 3}) {
			t.Fatalf("exception block %+v", b)
		}
		if b := qb[zeroDflt]; b == nil || b.limit() != 0 || b.InputTokens != nil {
			t.Fatalf("zero default block %+v", b)
		}
		m7NoLeak(t, raw, "635792468013")

		setEx(dflt, e.gid, rcQ("calls", "week", 246813579024))
		_, raw = e.list(t, e.owner, e.gid)
		m7NoLeak(t, raw, "813579246801", "635792468013")

		u := e.usage(t, e.owner, groupPath)
		for _, r := range u.Rows {
			switch r.LLMUpstream.ID {
			case exNum:
				if r.QuotaUnit == nil || *r.QuotaUnit != "tokens" {
					t.Fatalf("exception row %+v", r)
				}
			case dflt:
				if r.QuotaUnit == nil || *r.QuotaUnit != "calls" {
					t.Fatalf("default row %+v", r)
				}
			}
		}
	})

	t.Run("额度用完的提示", func(t *testing.T) {
		mk := func(c *http.Client, gid int64, name string) int64 {
			r := e.call(t, c, http.MethodPost, bpPath(gid), map[string]any{"name": name, "event": "message"})
			r.want(t, "createBlueprint", http.StatusCreated)
			return gcID(t, r.body)
		}
		a, b := mk(e.owner, e.gid, "反广告"), mk(e.owner, e.gid, "反刷屏")
		mk(e.owner, e.gid, "安静")
		foreign := mk(otherOwner, other, "别人的")
		now := time.Now().UTC().Truncate(time.Second)
		reset := now.Add(time.Hour)
		for i, id := range []int64{a, b, foreign} {
			f := records.QuotaFailure{BlueprintID: id, At: now.Add(time.Duration(i) * time.Minute), NodeID: "n3", NodeName: "判断广告", LLMUpstreamID: p, LLMUpstreamName: "plat", ResetAt: reset}
			if err := e.Records.MarkQuotaFailure(context.Background(), f); err != nil {
				t.Fatal(err)
			}
		}
		r := e.call(t, e.admin, http.MethodGet, failPath, nil)
		r.want(t, "quota failures", http.StatusOK)
		var l quotaFailuresJSON
		mustJSON(t, r.body, &l)
		if len(l.Items) != 2 || l.Items[0].BlueprintID != b || l.Items[1].BlueprintID != a {
			t.Fatalf("items %s", r.body)
		}
		it := l.Items[1]
		if it.BlueprintName != "反广告" || it.NodeID != "n3" || it.NodeName != "判断广告" || it.LLMUpstream.ID != p || it.LLMUpstream.Name != "plat" ||
			!it.ResetAt.Equal(reset) || !it.At.Equal(now) {
			t.Fatalf("item %+v", it)
		}
		if strings.Contains(string(r.body), "别人的") {
			t.Fatalf("foreign blueprint %s", r.body)
		}
	})
}
