//go:build integration

package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/botmsg"
	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/faketg"
)

type m55Since struct {
	mark   m5Mark
	record int64
	traces int
	files  int
}

func (e *plEnv) m55Mark(t *testing.T) m55Since {
	t.Helper()
	s := m55Since{mark: e.m5Mark(t), traces: e.m55Traces(t), files: m55Files(t, e.ImagesDir)}
	var last store.ExecutionRecord
	if err := e.DB.Order("id desc").Limit(1).Find(&last).Error; err != nil {
		t.Fatal(err)
	}
	s.record = last.ID
	return s
}

func (e *plEnv) m55Traces(t *testing.T) int {
	t.Helper()
	keys, err := e.Valkey.Keys(context.Background(), kv.TraceKey("*")).Result()
	if err != nil {
		t.Fatal(err)
	}
	return len(keys)
}

// m55NoSideEffects is SC-005: since the mark, a dry run made no Telegram action call and wrote no execution record,
// action log, temporary execution log or image file.
func m55NoSideEffects(t *testing.T, e *plEnv, since m55Since) {
	t.Helper()
	for meth, n := range since.mark.calls {
		if got := len(e.TG.Calls(meth, e.chat)); got != n {
			t.Fatalf("%s called %d times during the dry run", meth, got-n)
		}
	}
	if logs := e.m5Logs(t, since.mark); len(logs) != 0 {
		t.Fatalf("action logs %+v", logs)
	}
	var n int64
	if err := e.DB.Model(&store.ExecutionRecord{}).Where("id > ?", since.record).Count(&n).Error; err != nil || n != 0 {
		t.Fatalf("execution records %d %v", n, err)
	}
	if got := e.m55Traces(t); got != since.traces {
		t.Fatalf("temporary execution logs %d → %d", since.traces, got)
	}
	if got := m55Files(t, e.ImagesDir); got != since.files {
		t.Fatalf("image files %d → %d", since.files, got)
	}
}

type m55DryResp struct {
	code   int
	reason string
	header http.Header
	body   []byte
	trace  records.Trace
}

func (e *plEnv) m55DryRaw(t *testing.T, c *http.Client, bpID int64, body []byte) m55DryResp {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, e.BaseURL+bpPath(e.gid, gcIDs(bpID), "dry-run"), bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if e.onResp != nil {
		e.onResp(b)
	}
	out := m55DryResp{code: resp.StatusCode, reason: resp.Header.Get("X-Rulegram-Reason"), header: resp.Header, body: b}
	if resp.StatusCode == http.StatusOK {
		var v struct {
			Trace records.Trace `json:"trace"`
		}
		mustJSON(t, b, &v)
		out.trace = v.Trace
	}
	return out
}

func (e *plEnv) m55Dry(t *testing.T, c *http.Client, bpID int64, g map[string]any, sample map[string]any, images [][]byte) m55DryResp {
	t.Helper()
	body := map[string]any{"graph": g, "sample": sample}
	if images != nil {
		body["images"] = images
	}
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return e.m55DryRaw(t, c, bpID, b)
}

func (r m55DryResp) want(t *testing.T, what string, code int, reason string) {
	t.Helper()
	if r.code != code || reason != "" && r.reason != reason {
		t.Fatalf("%s: %d %q, want %d %q; body %s", what, r.code, r.reason, code, reason, r.body)
	}
}

func (r m55DryResp) ok(t *testing.T, what string) records.Trace {
	t.Helper()
	r.want(t, what, http.StatusOK, "")
	if r.trace.Trigger != records.TriggerDryRun || !strings.HasPrefix(r.trace.TaskID, "dry-") {
		t.Fatalf("%s: trigger %q task %q", what, r.trace.Trigger, r.trace.TaskID)
	}
	return r.trace
}

func m55Rec(id int64) map[string]any     { return map[string]any{"record_id": id} }
func m55TraceS(id string) map[string]any { return map[string]any{"trace_id": id} }

func m55FormMsg(text, bio string) map[string]any {
	return map[string]any{"form": map[string]any{"event": "message",
		"message": map[string]any{"text": text},
		"sender":  map[string]any{"name": "张三", "username": "zs", "bio": bio}}}
}

func (e *plEnv) m55Blueprint(t *testing.T, event string) int64 {
	t.Helper()
	e.seq++
	r := e.call(t, e.owner, http.MethodPost, bpPath(e.gid), map[string]any{"name": "dry" + strconv.Itoa(e.seq), "event": event})
	r.want(t, "createBlueprint", http.StatusCreated)
	return gcID(t, r.body)
}

func m55Ref(n map[string]any, ref string) map[string]any {
	n["ref"] = ref
	return n
}

func m55Usage(t *testing.T, e *plEnv, source string) int64 {
	t.Helper()
	var n int64
	if err := e.DB.Model(&store.UsageRecord{}).Where("source = ?", source).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *plEnv) m55NumericGetChat() int {
	n := 0
	for _, c := range e.TG.Calls("getChat") {
		if !strings.HasPrefix(c.Params["chat_id"], "@") {
			n++
		}
	}
	return n
}

// m55US7 runs inside TestMS55Acceptance so that -run TestMS55Acceptance/US7 picks it up.
func m55US7(t *testing.T) {
	t.Run("US7/record_sample_unsaved_graph", func(t *testing.T) {
		e, seen := m55Start(t, -1007701, nil)
		id, _ := e.only(t, e.jevChain("", plSource(false, false, false)))
		e.push(models.Message{Text: "免费领钱"})
		rec := e.latest(t, 1)
		since := e.m55Mark(t)
		g := plGraph(plSource(false, false, false), plJevDecision("d1", "金钱", e.jev, e.jevPreset, "是否包含金钱相关内容"), plLabels("x", "试"), m55Sink("r1"))
		start := time.Now()
		tr := e.m55Dry(t, e.owner, id, g, m55Rec(rec.ID), nil).ok(t, "dry run")
		if d := time.Since(start); d > 3*time.Second {
			t.Fatalf("dry run took %v", d)
		}
		if got := msPath(tr); !strings.Contains(got, "x") || len(tr.Steps) != 4 || tr.Snapshot.Message == nil || string(tr.Snapshot.Message.Text) != "免费领钱" {
			t.Fatalf("path %s steps %+v", got, tr.Steps)
		}
		if m55Usage(t, e, "dry_run") != 1 {
			t.Fatal("usage source dry_run")
		}
		m55NoSideEffects(t, e, since)
		m55NoToken(t, e, seen)
	})

	t.Run("US7/actions_planned", func(t *testing.T) {
		e, seen := m55Start(t, -1007702, nil)
		id := e.m55Blueprint(t, "message")
		g := m5Chain([]map[string]any{
			m5Action("del1", "delete_message", "a1", nil), m5Action("kick1", "kick", "a2", nil), m5Action("ban1", "ban", "a3", nil),
			m5Mute("mute1", "a4", 60), m55Ref(m5Send("send1", "请注意", nil), "a5"), m55Ref(m5DM("dm1", "admins", nil, "看看"), "a6"),
		},
			msLink("l1", "src", "message", "del1", "message"), msLink("l2", "src", "sender", "kick1", "participant"),
			msLink("l3", "src", "sender", "ban1", "participant"), msLink("l4", "src", "sender", "mute1", "participant"),
			msLink("l5", "src", "message", "dm1", "@about"))
		since := e.m55Mark(t)
		tr := e.m55Dry(t, e.owner, id, g, m55FormMsg("广告", ""), nil).ok(t, "dry run")
		for _, n := range []string{"del1", "kick1", "ban1", "mute1", "send1", "dm1"} {
			st := m5Step(t, tr, n)
			if st.Status != records.StatusOK || st.Action == nil || st.Action.Result != "dry_run" {
				t.Fatalf("%s: %+v %+v", n, st, st.Action)
			}
		}
		for _, n := range []string{"kick1", "ban1", "mute1"} {
			if a := m5Step(t, tr, n).Action; a.Target == nil || a.Target.Name != "张三" {
				t.Fatalf("%s target %+v", n, a.Target)
			}
		}
		if a := m5Step(t, tr, "send1").Action; !strings.Contains(a.Text, "请注意") {
			t.Fatalf("send text %q", a.Text)
		}
		dm := m5Step(t, tr, "dm1").Action
		if len(dm.Recipients) == 0 {
			t.Fatalf("dm %+v", dm)
		}
		for _, rc := range dm.Recipients {
			if rc.Result != "dry_run" || !strings.Contains(rc.Text, "看看") {
				t.Fatalf("recipient %+v", rc)
			}
		}
		if !strings.Contains(dm.Text, "看看") {
			t.Fatalf("dm text %q", dm.Text)
		}
		m55NoSideEffects(t, e, since)

		jr := e.m55Blueprint(t, "join_request")
		since = e.m55Mark(t)
		tr = e.m55Dry(t, e.owner, jr, m5JRGraph(`src.join_request.bio == ""`), map[string]any{"form": map[string]any{"event": "join_request",
			"applicant": map[string]any{"name": "申请人"}, "bio": "简介"}}, nil).ok(t, "join request dry run")
		if a := m5Step(t, tr, "app1").Action; a == nil || a.Result != "dry_run" {
			t.Fatalf("approve %+v", a)
		}
		m55NoSideEffects(t, e, since)
		m55NoToken(t, e, seen)
	})

	t.Run("US7/deleted_then_dm", func(t *testing.T) {
		e, seen := m55Start(t, -1007704, nil)
		id := e.m55Blueprint(t, "message")
		g := m5Chain([]map[string]any{m5Action("del1", "delete_message", "a1", nil), m55Ref(m5DM("dm1", "admins", nil, "看看"), "a2")},
			msLink("l1", "src", "message", "del1", "message"), msLink("l2", "src", "message", "dm1", "@about"))
		since := e.m55Mark(t)
		tr := e.m55Dry(t, e.owner, id, g, m55FormMsg("广告", ""), nil).ok(t, "dry run")
		dm := m5Step(t, tr, "dm1").Action
		if dm == nil || dm.Result != "dry_run" {
			t.Fatalf("dm %+v", dm)
		}
		for _, rc := range dm.Recipients {
			if !strings.Contains(rc.Text, botmsg.Text("zh-CN", botmsg.KindDMAboutDeleted, nil)) && !strings.Contains(rc.Text, botmsg.Text("en", botmsg.KindDMAboutDeleted, nil)) {
				t.Fatalf("recipient text %q", rc.Text)
			}
		}
		m55NoSideEffects(t, e, since)
		m55NoToken(t, e, seen)
	})

	t.Run("US7/basic_group_mute", func(t *testing.T) {
		root, seen := m55Start(t, -1007705, nil)
		e := root.m5Sub(t, -1007715, models.ChatTypeGroup)
		e.onResp = root.onResp
		id := e.m55Blueprint(t, "message")
		g := m5Chain([]map[string]any{m5Mute("mute1", "a1", 60), m55Ref(m5Send("send1", "x", nil), "a2")}, msLink("l1", "src", "sender", "mute1", "participant"))
		since := e.m55Mark(t)
		tr := e.m55Dry(t, e.owner, id, g, m55FormMsg("x", ""), nil).ok(t, "dry run")
		st := m5Step(t, tr, "mute1")
		if st.Status != records.StatusFailed || st.Action == nil || st.Action.Result != "failed" || st.Action.Reason != "chat_unsupported" || tr.Outcome != records.OutcomeFailed {
			t.Fatalf("mute %+v %+v", st, st.Action)
		}
		m55NoSideEffects(t, e, since)
		m55NoToken(t, root, seen)
	})

	t.Run("US7/graph_invalid", func(t *testing.T) {
		e, seen := m55Start(t, -1007706, nil)
		id := e.m55Blueprint(t, "message")
		g := plGraph(plSource(false, false, false), plJevDecision("d1", "金钱", e.jev+999, e.jevPreset, "x"))
		since := e.m55Mark(t)
		r := e.m55Dry(t, e.owner, id, g, m55FormMsg("x", ""), nil)
		r.want(t, "dry run", http.StatusUnprocessableEntity, "graph_invalid")
		s := e.bpSave(t, e.owner, id, 1, g)
		s.wantReason(t, "save", http.StatusUnprocessableEntity, "graph_invalid")
		var a, b gcErrJSON
		mustJSON(t, r.body, &a)
		mustJSON(t, s.body, &b)
		ja, _ := json.Marshal(a.Errors)
		jb, _ := json.Marshal(b.Errors)
		if len(a.Errors) == 0 || !bytes.Equal(ja, jb) {
			t.Fatalf("errors %s vs %s", ja, jb)
		}
		if n, _ := e.Valkey.Exists(context.Background(), kv.DryRateKey(e.gid)).Result(); n != 0 {
			t.Fatal("graph_invalid counted")
		}
		m55NoSideEffects(t, e, since)
		m55NoToken(t, e, seen)
	})

	t.Run("US7/event_mismatch_and_traces", func(t *testing.T) {
		e, seen := m55Start(t, -1007707, nil)
		id, _ := e.only(t, e.jevChain("", plSource(false, false, false)))
		e.debug(t, id, true)
		e.push(models.Message{Text: "hello"})
		rec := e.latest(t, 1)
		r := e.call(t, e.owner, http.MethodGet, bpPath(e.gid, gcIDs(id), "traces"), nil)
		r.want(t, "listBlueprintTraces", http.StatusOK)
		var traces struct {
			Items []struct {
				ID    string `json:"id"`
				Event string `json:"event"`
			} `json:"items"`
		}
		mustJSON(t, r.body, &traces)
		if len(traces.Items) == 0 || traces.Items[0].Event != "message" {
			t.Fatalf("traces %s", r.body)
		}
		join := e.m55Blueprint(t, "member_join")
		since := e.m55Mark(t)
		jg := plGraph(m55Source("member_join", nil), m55Sink("r1"))
		e.m55Dry(t, e.owner, join, jg, m55Rec(rec.ID), nil).want(t, "join graph with message record", http.StatusNotFound, "sample_not_found")
		e.m55Dry(t, e.owner, id, jg, m55Rec(rec.ID), nil).want(t, "join graph, message sample", http.StatusUnprocessableEntity, "sample_event_mismatch")
		e.m55Dry(t, e.owner, id, jg, m55TraceS(traces.Items[0].ID), nil).want(t, "join graph, message trace", http.StatusUnprocessableEntity, "sample_event_mismatch")
		e.m55Dry(t, e.owner, id, e.jevChain("", plSource(false, false, false)), m55TraceS(traces.Items[0].ID), nil).ok(t, "trace sample")
		m55NoSideEffects(t, e, since)
		m55NoToken(t, e, seen)
	})

	t.Run("US7/form", func(t *testing.T) {
		e, seen := m55Start(t, -1007708, nil)
		m55Grants(t, e, e.root, map[string]bool{"references": true, "images": true, "personal_channel": true}).want(t, "setGrantDefaults", http.StatusOK)
		m55AllowImages(t, e, e.jev)
		m55Channels(e)
		id := e.m55Blueprint(t, "message")
		g := e.jevChain("", m55Source("message", map[string]bool{"sender_profile": true, "references": true, "images": true, "personal_channel": true}))
		since := e.m55Mark(t)
		chats := e.m55NumericGetChat()
		tr := e.m55Dry(t, e.owner, id, g, m55FormMsg("进 @ch_a 领福利", "代发"), [][]byte{m55PNG(t, 300, 200), m55PNG(t, 200, 300)}).ok(t, "form dry run")
		if e.m55NumericGetChat() != chats {
			t.Fatal("getChat for the hand-filled sender")
		}
		if u, ok := m55Use(tr, "sender", "0"); !ok || u.Source != "sample" || u.Status != "ok" {
			t.Fatalf("profiles %+v", tr.Profiles)
		}
		if !strings.Contains(m55Mat(t, tr), "代发") {
			t.Fatal("bio not in material")
		}
		if m55LookupCalls(e, "ch_a") == 0 {
			t.Fatal("@ch_a not looked up")
		}
		if sent := fakellm.Images(m55LastBody(e, "jev"), fakellm.ProtocolJev); len(sent) != 2 {
			t.Fatalf("sent %d images", len(sent))
		}
		if len(e.TG.Calls("getFile")) != 0 {
			t.Fatal("getFile for uploads")
		}
		m55NoSideEffects(t, e, since)
		m55NoToken(t, e, seen)
	})

	t.Run("US7/stored_images", func(t *testing.T) {
		e, seen, _ := m55StoreStart(t, -1007709, true)
		src := m55Source("message", m55ImagesOn)
		stored, _ := e.only(t, e.m55StoredChain(src, "stored"))
		m55Photo1(t, e, "p1")
		e.push(m55Photo("p1", 300, 200))
		recA := e.latest(t, 1)
		meta, _ := e.only(t, e.m55StoredChain(src, "metadata"))
		m55Photo1(t, e, "p2")
		e.push(m55Photo("p2", 300, 200))
		recB := e.latest(t, 2)
		if recB.BlueprintID != meta {
			t.Fatalf("record B %+v", recB.plRecordJSON)
		}

		since := e.m55Mark(t)
		files := len(e.TG.Calls("getFile"))
		tr := e.m55Dry(t, e.owner, stored, e.m55StoredChain(src, "stored"), m55Rec(recA.ID), nil).ok(t, "stored sample")
		if len(e.TG.Calls("getFile")) != files {
			t.Fatal("getFile for a stored image")
		}
		if it, ok := m55Entry(tr, "photo"); !ok || it.Status != "ok" || it.Stored {
			t.Fatalf("entry %+v", tr.Images)
		}
		tr = e.m55Dry(t, e.owner, meta, e.m55StoredChain(src, "metadata"), m55Rec(recB.ID), nil).ok(t, "metadata sample")
		if len(e.TG.Calls("getFile")) == files {
			t.Fatal("not stored, but not downloaded")
		}
		if it, ok := m55Entry(tr, "photo"); !ok || it.Status != "ok" {
			t.Fatalf("entry %+v", tr.Images)
		}
		e.TG.SetFileMode("p2", faketg.FileGone)
		tr = e.m55Dry(t, e.owner, meta, e.m55StoredChain(src, "metadata"), m55Rec(recB.ID), nil).ok(t, "gone sample")
		if it, ok := m55Entry(tr, "photo"); !ok || it.Status != "unavailable" {
			t.Fatalf("entry %+v", tr.Images)
		}
		m55NoSideEffects(t, e, since)
		m55NoToken(t, e, seen)
	})

	t.Run("US7/rate_limited", func(t *testing.T) {
		e, seen := m55Start(t, -1007710, nil)
		id := e.m55Blueprint(t, "message")
		g := plGraph(plSource(false, false, false), m55Sink("r1"))
		since := e.m55Mark(t)
		for i := 0; i < 10; i++ {
			e.m55Dry(t, e.owner, id, g, m55FormMsg("x", ""), nil).ok(t, "dry run "+strconv.Itoa(i))
		}
		r := e.m55Dry(t, e.owner, id, g, m55FormMsg("x", ""), nil)
		r.want(t, "11th", http.StatusTooManyRequests, "dry_run_rate_limited")
		if s, err := strconv.Atoi(r.header.Get("Retry-After")); err != nil || s < 1 || s > 60 {
			t.Fatalf("Retry-After %q", r.header.Get("Retry-After"))
		}
		m55NoSideEffects(t, e, since)
		m55NoToken(t, e, seen)
	})

	t.Run("US7/not_granted", func(t *testing.T) {
		e, seen := m55Start(t, -1007711, nil)
		m55Channels(e)
		id := e.m55Blueprint(t, "message")
		g := e.jevChain("", m55Source("message", map[string]bool{"references": true}))
		since := e.m55Mark(t)
		tr := e.m55Dry(t, e.owner, id, g, m55FormMsg("进 @ch_a", ""), nil).ok(t, "dry run")
		if en := m55Enrichment(t, tr); en.References != records.EnrichmentNotGranted {
			t.Fatalf("enrichment %+v", en)
		}
		if m55LookupCalls(e, "") != 0 {
			t.Fatal("looked up without the grant")
		}
		m55NoSideEffects(t, e, since)
		m55NoToken(t, e, seen)
	})

	t.Run("US7/record_and_stop_steps", func(t *testing.T) {
		e, seen := m55Start(t, -1007713, nil)
		id := e.m55Blueprint(t, "message")
		g := plGraph(plSource(false, false, false), plLabels("a", "广告"), m55Sink("r1"), plLabels("b", "后加"), msStop("s1"))
		since := e.m55Mark(t)
		tr := e.m55Dry(t, e.owner, id, g, m55FormMsg("x", ""), nil).ok(t, "dry run")
		rec := m5Step(t, tr, "r1").Record
		if rec == nil || !rec.WouldRecord || len(rec.Labels) != 1 || rec.Labels[0] != "广告" || rec.ImageStorage != "metadata" || rec.Downgraded {
			t.Fatalf("record %+v", rec)
		}
		if st := m5Step(t, tr, "s1"); st.Stop != "would_stop" {
			t.Fatalf("stop %+v", st)
		}
		if len(tr.Labels) != 2 {
			t.Fatalf("labels %v", tr.Labels)
		}
		m55NoSideEffects(t, e, since)
		m55NoToken(t, e, seen)
	})

	t.Run("US7/permissions", func(t *testing.T) {
		e, seen := m55Start(t, -1007714, nil)
		id := e.m55Blueprint(t, "message")
		g := plGraph(plSource(false, false, false), m55Sink("r1"))
		since := e.m55Mark(t)
		e.m55Dry(t, e.plain, id, g, m55FormMsg("x", ""), nil).want(t, "plain member", http.StatusNotFound, "")
		e.m55Dry(t, e.admin, id, g, m55FormMsg("x", ""), nil).ok(t, "group admin")
		m55NoSideEffects(t, e, since)
		m55NoToken(t, e, seen)
	})

	t.Run("US7/errors", func(t *testing.T) {
		e, seen := m55Start(t, -1007716, nil)
		other := e.m5Sub(t, -1007726, models.ChatTypeSupergroup)
		other.only(t, other.jevChain("", plSource(false, false, false)))
		other.push(models.Message{Text: "别的群"})
		orec := other.latest(t, 1)
		id := e.m55Blueprint(t, "message")
		g := plGraph(plSource(false, false, false), m55Sink("r1"))
		since := e.m55Mark(t)
		e.m55Dry(t, e.owner, id, g, m55Rec(orec.ID), nil).want(t, "other group record", http.StatusNotFound, "sample_not_found")
		e.m55Dry(t, e.owner, id, g, m55TraceS("nope-1"), nil).want(t, "unknown trace", http.StatusNotFound, "sample_not_found")
		e.m55Dry(t, e.owner, id, g, m55FormMsg(strings.Repeat("长", 4097), ""), nil).want(t, "long text", http.StatusUnprocessableEntity, "sample_invalid")
		e.m55Dry(t, e.owner, id, g, map[string]any{}, nil).want(t, "empty sample", http.StatusUnprocessableEntity, "")
		e.m55Dry(t, e.owner, id, g, map[string]any{"record_id": 1, "trace_id": "x"}, nil).want(t, "two keys", http.StatusUnprocessableEntity, "")
		img := m55PNG(t, 10, 10)
		e.m55Dry(t, e.owner, id, g, m55FormMsg("x", ""), [][]byte{img, img, img, img, img}).want(t, "5 images", http.StatusUnprocessableEntity, "")
		e.m55Dry(t, e.owner, id, g, m55FormMsg("x", ""), [][]byte{bytes.Repeat([]byte{1}, 4<<20+1)}).want(t, "big image", http.StatusUnprocessableEntity, "sample_invalid")
		big := append([]byte(`{"graph":{},"sample":{"trace_id":"`), bytes.Repeat([]byte("a"), 25<<20)...)
		big = append(big, []byte(`"}}`)...)
		bad := plGraph(plSource(false, false, false), plJevDecision("d1", "金钱", e.jev+999, e.jevPreset, "x"))
		e.m55Dry(t, e.owner, id, bad, m55FormMsg("x", ""), [][]byte{bytes.Repeat([]byte{1}, 4<<20+1)}).want(t, "bad graph big image", http.StatusUnprocessableEntity, "graph_invalid")
		e.m55DryRaw(t, e.owner, id, big).want(t, "25 MiB", http.StatusRequestEntityTooLarge, "")
		e.m55Dry(t, e.owner, id+999, g, m55FormMsg("x", ""), nil).want(t, "unknown blueprint", http.StatusNotFound, "blueprint_not_found")
		if n, _ := e.Valkey.Exists(context.Background(), kv.DryRateKey(e.gid)).Result(); n != 0 {
			t.Fatal("rejected samples counted")
		}
		// A key of the wrong type makes the rate-limit script fail the way an unreachable Valkey does.
		if err := e.Valkey.HSet(context.Background(), kv.DryRateKey(e.gid), "x", "1").Err(); err != nil {
			t.Fatal(err)
		}
		e.m55Dry(t, e.owner, id, g, m55FormMsg("x", ""), nil).want(t, "valkey unavailable", http.StatusServiceUnavailable, "dry_run_unavailable")
		m55NoSideEffects(t, e, since)
		m55NoToken(t, e, seen)
	})
}
