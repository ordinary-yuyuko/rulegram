//go:build integration

package app_test

import (
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/go-telegram/bot/models"
)

func TestMS4Acceptance(t *testing.T) {
	const chat = int64(-1008901)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	e.TG.SetUserBio(plMemberID, "I like coins")

	d := e.bpCreate(t, e.owner, "money-check")
	if d.CurrentVersion != 1 || len(d.Graph.Nodes) != 1 || d.Graph.Nodes[0].Kind != "event_source" {
		t.Fatalf("new blueprint: %+v", d)
	}
	r := e.bpSave(t, e.owner, d.ID, 1, e.jevChain("疑似广告", plSource(false, true, true)))
	r.want(t, "saveBlueprintVersion", http.StatusCreated)
	var sv bpSavedJSON
	mustJSON(t, r.body, &sv)
	if sv.Version.Version != 2 || len(sv.Warnings) != 0 {
		t.Fatalf("saved: %s", r.body)
	}
	e.setEnabled(t, d.ID, true)
	if got := e.bpGet(t, e.owner, d.ID); !got.Enabled || got.CurrentVersion != 2 || len(got.Graph.Nodes) != 4 {
		t.Fatalf("blueprint after enable: %+v", got)
	}

	e.push(models.Message{Text: "转账 500 给我"})
	e.WaitRecords(t, e.gid, 1, plWait)
	e.WaitIdle(t)

	page := e.list(t, e.owner, url.Values{})
	if len(page.Items) != 1 {
		t.Fatalf("records: %+v", page)
	}
	it := page.Items[0]
	if it.BlueprintID != d.ID || it.BlueprintName != "money-check" || it.Version != 2 || it.Event != "message" ||
		!slices.Equal(it.Labels, []string{"疑似广告"}) || it.Summary.Excerpt != "转账 500 给我" ||
		len(it.Summary.Answers) != 1 || it.Summary.Answers[0].Question != "money" || it.Summary.Answers[0].Probability == nil {
		t.Fatalf("list item: %+v", it)
	}

	dt := e.detail(t, e.owner, it.ID)
	tr := dt.Trace
	if !slices.Equal(stepKinds(tr), []string{"event_source", "decision", "add_labels", "record_sink"}) || tr.Outcome != "ended" ||
		tr.Recorded == nil || *tr.Recorded != "r1" || !slices.Equal(tr.Labels, []string{"疑似广告"}) || tr.Steps[3].Port == nil || *tr.Steps[3].Port != "out" {
		t.Fatalf("steps %v outcome %s", stepKinds(tr), tr.Outcome)
	}
	dec := tr.Steps[1].Decision
	if dec == nil || dec.Model == "" || dec.KeyType != "platform" || dec.Answers["money"].Probability == nil ||
		*dec.Answers["money"].Probability != *it.Summary.Answers[0].Probability {
		t.Fatalf("decision step: %+v", dec)
	}
	if len(dt.Graph.Nodes) != 4 {
		t.Fatalf("graph of the record: %+v", dt.Graph)
	}
	if keys := e.taskKeys(t); len(keys) != 0 {
		t.Fatalf("staging left: %v", keys)
	}
}
