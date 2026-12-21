//go:build integration

package app_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/records"
)

func m55Sink(id string) map[string]any {
	return map[string]any{"id": id, "kind": "record_sink", "ref": id, "name": "记录" + id, "position": map[string]any{"x": 720, "y": 0},
		"config": map[string]any{"image_storage": "metadata"}}
}

func m55LabelStep(tr records.Trace, id string) *records.StepLabels {
	for _, s := range tr.Steps {
		if s.NodeID == id {
			return s.Labels
		}
	}
	return nil
}

func m55Listed(t *testing.T, e *plEnv, id int64, labels ...string) bool {
	t.Helper()
	for _, it := range e.list(t, e.owner, url.Values{"label": labels}).Items {
		if it.ID == id {
			return true
		}
	}
	return false
}

// m55US5 runs inside TestMS55Acceptance so that -run TestMS55Acceptance/US5 picks it up.
func m55US5(t *testing.T) {
	t.Run("US5/1_two_labels", func(t *testing.T) {
		e, _ := m55Start(t, -1005591, nil)
		e.only(t, plGraph(plSource(false, false, false), plLabels("l1", "ad"), plLabels("l2", "link"), m55Sink("r1")))
		e.push(models.Message{Text: "两个标签"})
		d := e.latest(t, 1)
		if !slices.Equal(d.Labels, []string{"ad", "link"}) || !slices.Equal(d.Trace.Labels, []string{"ad", "link"}) || d.Trace.Recorded == nil || *d.Trace.Recorded != "r1" {
			t.Fatalf("labels %v trace %v recorded %v", d.Labels, d.Trace.Labels, d.Trace.Recorded)
		}
		for _, q := range [][]string{{"ad"}, {"link"}, {"ad", "other"}} {
			if !m55Listed(t, e, d.ID, q...) {
				t.Errorf("?label=%v misses the record", q)
			}
		}
		if m55Listed(t, e, d.ID, "other") || m55Listed(t, e, d.ID, "AD") {
			t.Error("unrelated label matched")
		}
	})

	t.Run("US5/2_after_record", func(t *testing.T) {
		e, _ := m55Start(t, -1005592, nil)
		e.only(t, plGraph(plSource(false, false, false), plLabels("l1", "ad"), m55Sink("r1"), plLabels("l2", "link")))
		e.push(models.Message{Text: "后面的标签"})
		d := e.latest(t, 1)
		if !slices.Equal(d.Labels, []string{"ad", "link"}) {
			t.Fatalf("labels %v", d.Labels)
		}
	})

	t.Run("US5/3_record_extra", func(t *testing.T) {
		e, _ := m55Start(t, -1005593, nil)
		d := e.bpCreate(t, e.owner, "two-sinks")
		got := e.msSaveIssues(t, d.ID, plGraph(plSource(false, false, false), m55Sink("r1"), m55Sink("r2")))
		if !slices.Equal(got, []string{"nodes/r2 record_extra"}) {
			t.Fatalf("issues %q", got)
		}
	})

	t.Run("US5/4_labels_not_kept", func(t *testing.T) {
		e, _ := m55Start(t, -1005594, nil)
		d := e.bpCreate(t, e.owner, "no-sink")
		r := e.bpSave(t, e.owner, d.ID, 1, plGraph(plSource(false, false, false), plLabels("l1", "ad"), plLabels("l2", "link")))
		r.want(t, "save labels only", http.StatusCreated)
		var sv bpSavedJSON
		mustJSON(t, r.body, &sv)
		want := []bpWarningJSON{{Location: "nodes/l1", Code: "labels_not_kept"}, {Location: "nodes/l2", Code: "labels_not_kept"}}
		if !slices.Equal(sv.Warnings, want) {
			t.Fatalf("warnings %+v", sv.Warnings)
		}
	})

	t.Run("US5/5_over_ten", func(t *testing.T) {
		e, _ := m55Start(t, -1005595, nil)
		var all []string
		for i := range 12 {
			all = append(all, fmt.Sprint("t", i))
		}
		e.only(t, plGraph(plSource(false, false, false), plLabels("l1", all[:6]...), plLabels("l2", all[6:]...), m55Sink("r1")))
		e.push(models.Message{Text: "十二个"})
		d := e.latest(t, 1)
		if !slices.Equal(d.Labels, all[:10]) {
			t.Fatalf("labels %v", d.Labels)
		}
		l := m55LabelStep(d.Trace, "l2")
		if l == nil || !slices.Equal(l.Added, all[6:10]) || !slices.Equal(l.Dropped, all[10:]) {
			t.Fatalf("step %+v", l)
		}
	})

	t.Run("US5/6_bad_configs", func(t *testing.T) {
		e, _ := m55Start(t, -1005596, nil)
		d := e.bpCreate(t, e.owner, "bad-labels")
		eleven := make([]string, 11)
		for i := range eleven {
			eleven[i] = fmt.Sprint("x", i)
		}
		for _, tc := range []struct {
			labels []string
			want   string
		}{
			{[]string{}, "nodes/l1/config/labels required"},
			{eleven, "nodes/l1/config/labels too_many"},
			{[]string{strings.Repeat("长", 33)}, "nodes/l1/config/labels/0 too_long"},
			{[]string{"ad", "ad"}, "nodes/l1/config/labels/1 duplicate"},
		} {
			got := e.msSaveIssues(t, d.ID, plGraph(plSource(false, false, false), plLabels("l1", tc.labels...), m55Sink("r1")))
			if !slices.Equal(got, []string{tc.want}) {
				t.Errorf("%v: issues %q", tc.labels, got)
			}
		}
	})

	t.Run("US5/7_not_recorded", func(t *testing.T) {
		e, _ := m55Start(t, -1005597, nil)
		g := graph2([]any{plSource(false, false, false), plLabels("l1", "ad"), msCondNode("c1", "c1", "false"), m55Sink("r1")},
			[]any{edge("x1", "src", "l1"), edge("x2", "l1", "c1"), msLink("x3", "c1", "yes", "r1", "in")})
		id, _ := e.only(t, g)
		e.debug(t, id, true)
		e.push(models.Message{Text: "没走到"})
		ts := e.waitTraces(t, id, 1)
		e.WaitIdle(t)
		if n := e.recordCount(t); n != 0 {
			t.Fatalf("records %d", n)
		}
		if ts[0].Recorded || ts[0].Event != "message" {
			t.Fatalf("summary %+v", ts[0])
		}
		tr := e.trace(t, id, ts[0].ID).Trace
		if tr.Recorded != nil || !slices.Equal(tr.Labels, []string{"ad"}) {
			t.Fatalf("trace recorded %v labels %v", tr.Recorded, tr.Labels)
		}
	})

	t.Run("US5/8_list_labels", func(t *testing.T) {
		e, _ := m55Start(t, -1005598, nil)
		e.only(t, plGraph(plSource(false, false, false), plLabels("l1", "ad", "link"), m55Sink("r1")))
		e.push(models.Message{Text: "一"})
		e.latest(t, 1)
		e.only(t, plGraph(plSource(false, false, false), m55Sink("r1")))
		e.push(models.Message{Text: "二"})
		e.latest(t, 2)
		e.WaitIdle(t)
		items := e.list(t, e.owner, nil).Items
		if len(items) != 2 || items[0].Labels == nil || len(items[0].Labels) != 0 || !slices.Equal(items[1].Labels, []string{"ad", "link"}) {
			t.Fatalf("items %+v", items)
		}
		q := url.Values{}
		for i := range 11 {
			q.Add("label", fmt.Sprint("q", i))
		}
		e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/records?"+q.Encode(), nil).want(t, "11 labels", http.StatusUnprocessableEntity)
		q.Del("label")
		for i := range 10 {
			q.Add("label", fmt.Sprint("q", i))
		}
		e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/records?"+q.Encode(), nil).want(t, "10 labels", http.StatusOK)
	})
}
