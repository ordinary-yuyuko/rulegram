//go:build integration

package app_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/records"
)

type gsbSavedJSON struct {
	Version struct {
		Version int `json:"version"`
	} `json:"version"`
	PendingSendNodes []string `json:"pending_send_nodes"`
}

type gsbPendingJSON struct {
	PendingSendNodes []string `json:"pending_send_nodes"`
}

func gsbSaveAs(t *testing.T, e *plEnv, c *http.Client, id int64, base int, g map[string]any) gsbSavedJSON {
	t.Helper()
	r := e.bpSave(t, c, id, base, g)
	r.want(t, "saveBlueprintVersion", http.StatusCreated)
	var out gsbSavedJSON
	mustJSON(t, r.body, &out)
	if out.PendingSendNodes == nil {
		t.Fatalf("save response without pending_send_nodes: %s", r.body)
	}
	return out
}

func gsbEnable(t *testing.T, e *plEnv, c *http.Client, id int64, base int, ids ...string) gcResp {
	t.Helper()
	return e.call(t, c, http.MethodPost, bpPath(e.gid, gcIDs(id), "send-nodes", "enable"), map[string]any{"base_version": base, "node_ids": ids})
}

func gsbPending(t *testing.T, e *plEnv, c *http.Client, path string) []string {
	t.Helper()
	r := e.call(t, c, http.MethodGet, path, nil)
	r.want(t, "GET "+path, http.StatusOK)
	var out gsbPendingJSON
	mustJSON(t, r.body, &out)
	if out.PendingSendNodes == nil {
		t.Fatalf("%s without pending_send_nodes: %s", path, r.body)
	}
	return out.PendingSendNodes
}

func gsbSentTexts(e *plEnv, text string) int {
	n := 0
	for _, m := range e.TG.Sent(e.chat) {
		if m.Text == text {
			n++
		}
	}
	return n
}

func gsbStep(t *testing.T, tr records.Trace, id string) records.Step {
	t.Helper()
	for _, s := range tr.Steps {
		if s.NodeID == id {
			return s
		}
	}
	t.Fatalf("no step %s in %+v", id, tr.Steps)
	return records.Step{}
}

func gsbSend(id, text string) map[string]any {
	n := m5Send(id, text, nil)
	n["ref"] = id
	return n
}

func gsbSendChain(text string) map[string]any {
	return m5Chain([]map[string]any{gsbSend("m1", text), plLabels("l1", "after"), plRecord("")})
}

func TestGSBUS3AdminSendNodeHeldUntilOwnerEnables(t *testing.T) {
	const chat = int64(-1003301)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	e.m5SendPerMinute(t, 1)
	d := e.bpCreate(t, e.owner, "held")
	saved := gsbSaveAs(t, e, e.admin, d.ID, 1, gsbSendChain("hello"))
	if !slices.Equal(saved.PendingSendNodes, []string{"m1"}) || saved.Version.Version != 2 {
		t.Fatalf("admin save = %+v", saved)
	}
	e.setEnabled(t, d.ID, true)
	if got := gsbPending(t, e, e.owner, bpPath(e.gid, gcIDs(d.ID))); !slices.Equal(got, []string{"m1"}) {
		t.Fatalf("getBlueprint pending %v", got)
	}
	if got := gsbPending(t, e, e.admin, bpPath(e.gid, gcIDs(d.ID), "versions", "2")); !slices.Equal(got, []string{"m1"}) {
		t.Fatalf("getBlueprintVersion 2 pending %v", got)
	}
	if got := gsbPending(t, e, e.owner, bpPath(e.gid, gcIDs(d.ID), "versions", "1")); len(got) != 0 {
		t.Fatalf("getBlueprintVersion 1 pending %v", got)
	}

	e.push(models.Message{ID: 33001, Text: "first"})
	tr := e.latest(t, 1).Trace
	m1 := gsbStep(t, tr, "m1")
	if m1.Held != records.HeldOwnerEnable || m1.Status != records.StatusOK || m1.Port == nil || *m1.Port != "out" || m1.Action != nil || m1.Error != nil {
		t.Fatalf("held step %+v", m1)
	}
	if l := gsbStep(t, tr, "l1"); l.Labels == nil || !slices.Contains(l.Labels.Added, "after") {
		t.Fatalf("node after the held one %+v", l)
	}
	if tr.Outcome == records.OutcomeFailed || tr.Recorded == nil {
		t.Fatalf("outcome %s recorded %v", tr.Outcome, tr.Recorded)
	}
	e.WaitIdle(t)
	if n := gsbSentTexts(e, "hello"); n != 0 {
		t.Fatalf("held node sent %d messages", n)
	}
	for _, l := range gsbActionLogs(t, e.AppEnv, chat) {
		if l.Action == "send_message" {
			t.Fatalf("held node wrote an action log %+v", l)
		}
	}

	gsbEnable(t, e, e.admin, d.ID, 2, "m1").want(t, "admin enableSendNodes", http.StatusForbidden)
	gsbEnable(t, e, e.owner, d.ID, 1, "m1").wantReason(t, "stale enableSendNodes", http.StatusConflict, "version_conflict")
	gsbEnable(t, e, e.owner, d.ID, 2, "r1").wantReason(t, "enableSendNodes not pending", http.StatusUnprocessableEntity, "invalid_input")
	r := gsbEnable(t, e, e.owner, d.ID, 2, "m1")
	r.want(t, "owner enableSendNodes", http.StatusCreated)
	var en gsbSavedJSON
	mustJSON(t, r.body, &en)
	if en.Version.Version != 3 || en.PendingSendNodes == nil || len(en.PendingSendNodes) != 0 {
		t.Fatalf("enable = %s", r.body)
	}
	if got := gsbPending(t, e, e.owner, bpPath(e.gid, gcIDs(d.ID))); len(got) != 0 {
		t.Fatalf("pending after enable %v", got)
	}

	e.push(models.Message{ID: 33002, Text: "second"})
	tr = e.latest(t, 2).Trace
	if m1 := gsbStep(t, tr, "m1"); m1.Held != "" || m1.Action == nil || m1.Action.Result != "ok" {
		t.Fatalf("enabled step %+v", m1)
	}
	e.WaitIdle(t)
	if n := gsbSentTexts(e, "hello"); n != 1 {
		t.Fatalf("enabled node sent %d messages", n)
	}

	saved = gsbSaveAs(t, e, e.admin, d.ID, 3, gsbSendChain("changed"))
	if !slices.Equal(saved.PendingSendNodes, []string{"m1"}) {
		t.Fatalf("admin change pending %v", saved.PendingSendNodes)
	}
	gsbEnable(t, e, e.root, d.ID, 4, "m1").want(t, "root enableSendNodes", http.StatusCreated)
	if got := gsbPending(t, e, e.owner, bpPath(e.gid, gcIDs(d.ID))); len(got) != 0 {
		t.Fatalf("pending after root enable %v", got)
	}
}

func TestGSBUS3WhatCountsAsChanged(t *testing.T) {
	const chat = int64(-1003302)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	d := e.bpCreate(t, e.owner, "changes")
	g := gsbSendChain("hello")
	if s := gsbSaveAs(t, e, e.owner, d.ID, 1, g); len(s.PendingSendNodes) != 0 {
		t.Fatalf("owner add pending %v", s.PendingSendNodes)
	}

	moved := gsbSendChain("hello")
	for _, n := range moved["nodes"].([]any) {
		if m := n.(map[string]any); m["id"] == "m1" {
			m["position"] = map[string]any{"x": 999, "y": 42}
			m["name"] = "改了名字"
		}
	}
	if s := gsbSaveAs(t, e, e.admin, d.ID, 2, moved); len(s.PendingSendNodes) != 0 {
		t.Fatalf("admin move/rename pending %v", s.PendingSendNodes)
	}
	if s := gsbSaveAs(t, e, e.admin, d.ID, 3, gsbSendChain("admin text")); !slices.Equal(s.PendingSendNodes, []string{"m1"}) {
		t.Fatalf("admin config change pending %v", s.PendingSendNodes)
	}
	if s := gsbSaveAs(t, e, e.owner, d.ID, 4, gsbSendChain("admin text")); !slices.Equal(s.PendingSendNodes, []string{"m1"}) {
		t.Fatalf("owner save without touching m1 pending %v", s.PendingSendNodes)
	}
	if s := gsbSaveAs(t, e, e.owner, d.ID, 5, gsbSendChain("owner text")); len(s.PendingSendNodes) != 0 {
		t.Fatalf("owner change pending %v", s.PendingSendNodes)
	}

	if s := gsbSaveAs(t, e, e.admin, d.ID, 6, gsbSendChain("again")); !slices.Equal(s.PendingSendNodes, []string{"m1"}) {
		t.Fatalf("admin change pending %v", s.PendingSendNodes)
	}
	noSend := m5Chain([]map[string]any{plLabels("l1", "after"), plRecord("")})
	if s := gsbSaveAs(t, e, e.admin, d.ID, 7, noSend); len(s.PendingSendNodes) != 0 {
		t.Fatalf("admin delete pending %v", s.PendingSendNodes)
	}
}

func TestGSBUS3Switches(t *testing.T) {
	const chat = int64(-1003303)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	path := "/api/groups/" + gcIDs(e.gid)

	e.call(t, e.admin, http.MethodPut, path+"/send-nodes-delegation", map[string]any{"enabled": true}).want(t, "admin setSendNodesDelegation", http.StatusForbidden)
	e.call(t, e.admin, http.MethodPut, path+"/service-bot-delegation", map[string]any{"enabled": true}).want(t, "admin setServiceBotDelegation", http.StatusForbidden)
	r := e.call(t, e.admin, http.MethodPut, path+"/settings", map[string]any{"delete_service_messages": []string{}, "mute_channel_as_ban": false,
		"service_bot_delegation": true, "send_nodes_delegation": true})
	if r.code != http.StatusOK && r.code != http.StatusUnprocessableEntity {
		t.Fatalf("setGroupSettings with switch fields: %d %s", r.code, r.body)
	}
	if g := dbGroup(t, e.AppEnv, chat); g.ServiceBotDelegation || g.SendNodesDelegation {
		t.Fatalf("switches changed through settings: %+v", g)
	}

	d := e.bpCreate(t, e.owner, "switches")
	two := m5Chain([]map[string]any{gsbSend("m1", "one"), gsbSend("m2", "two"), plRecord("")})
	if s := gsbSaveAs(t, e, e.admin, d.ID, 1, two); !slices.Equal(s.PendingSendNodes, []string{"m1", "m2"}) {
		t.Fatalf("admin add pending %v", s.PendingSendNodes)
	}
	gsbEnable(t, e, e.owner, d.ID, 2, "m2").want(t, "enableSendNodes m2", http.StatusCreated)

	e.call(t, e.owner, http.MethodPut, path+"/send-nodes-delegation", map[string]any{"enabled": true}).want(t, "setSendNodesDelegation", http.StatusOK)
	if g := dbGroup(t, e.AppEnv, chat); !g.SendNodesDelegation || g.ServiceBotDelegation {
		t.Fatalf("after owner switch: %+v", g)
	}
	var body struct {
		SendNodes struct {
			Delegation bool `json:"delegation"`
		} `json:"send_nodes"`
		AllowedActions []string `json:"allowed_actions"`
	}
	r = e.call(t, e.admin, http.MethodGet, path, nil)
	r.want(t, "getGroup", http.StatusOK)
	mustJSON(t, r.body, &body)
	if !body.SendNodes.Delegation || !slices.Contains(body.AllowedActions, "group.send_nodes.manage") || slices.Contains(body.AllowedActions, "group.send_nodes.enable") {
		t.Fatalf("admin's group = %s", r.body)
	}

	three := m5Chain([]map[string]any{gsbSend("m1", "one changed"), gsbSend("m2", "two changed"), gsbSend("m3", "three"), plRecord("")})
	if s := gsbSaveAs(t, e, e.admin, d.ID, 3, three); !slices.Equal(s.PendingSendNodes, []string{"m1"}) {
		t.Fatalf("admin with switch on pending %v", s.PendingSendNodes)
	}
}

func TestGSBUS3DryRunHeld(t *testing.T) {
	const chat = int64(-1003304)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	d := e.bpCreate(t, e.owner, "dry")
	g := gsbSendChain("dry hello")

	tr := e.m55Dry(t, e.admin, d.ID, g, m55FormMsg("hi", ""), nil).ok(t, "admin dry run")
	if s := gsbStep(t, tr, "m1"); s.Held != records.HeldOwnerEnable || s.Action != nil {
		t.Fatalf("admin dry run step %+v", s)
	}
	if s := gsbStep(t, tr, "l1"); s.Status != records.StatusOK {
		t.Fatalf("after held %+v", s)
	}
	tr = e.m55Dry(t, e.owner, d.ID, g, m55FormMsg("hi", ""), nil).ok(t, "owner dry run")
	if s := gsbStep(t, tr, "m1"); s.Held != "" || s.Action == nil {
		t.Fatalf("owner dry run step %+v", s)
	}
}
