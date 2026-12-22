package exportpack

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/material"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
)

var allOptions = []string{"group", "user_ids", "names", "profiles", "contacts", "links"}

func markOption(m mark) string {
	if slices.Equal(m.Keys, []string{contactsKey}) {
		return "contacts"
	}
	for _, k := range m.Keys[:len(m.Keys)-1] {
		switch k {
		case "material.InviteLink.creator":
			return "group"
		case "records.Trace.profiles":
			return "profiles"
		}
	}
	leaf := m.Keys[len(m.Keys)-1]
	switch fieldTable[leaf] {
	case hGroup:
		return "group"
	case hUserIDs:
		return "user_ids"
	case hNames:
		return "names"
	case hLinks:
		return "links"
	case hProfiles:
		return "profiles"
	case hRedactDrop:
		return "*"
	case hSenderChat:
		if slices.Contains(m.Keys, "material.Snapshot.chat") {
			return "group"
		}
		if strings.HasSuffix(leaf, ".id") {
			return "user_ids"
		}
		return "names"
	}
	return ""
}

func buildRedacted(t *testing.T, fx fixture, opts []string) string {
	t.Helper()
	l := newLinerWith(fakeVersions(map[int64]blueprint.Graph{fx.Trace.VersionID: fx.Graph}))
	if opts != nil {
		l.redaction = &opts
	}
	l.group = groupInfo{ChatID: -1009876, Title: "Current Group", Username: sp("curgroup")}
	ln, err := l.line(t.Context(), fx.Record, fx.Trace)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(ln)
	return string(b)
}

func checkMarks(t *testing.T, fx fixture, doc string, gone func(opt string) bool) {
	t.Helper()
	for _, m := range fx.Marks {
		want := !alwaysDropped(m) && !gone(markOption(m))
		if got := appears(doc, m); got != want {
			t.Errorf("%s (%s, option %q): present %v, want %v", m.Path, m.Value, markOption(m), got, want)
		}
	}
}

func TestRedactEachOption(t *testing.T) {
	for _, opt := range allOptions {
		t.Run(opt, func(t *testing.T) {
			fx := newFixture(t)
			doc := buildRedacted(t, fx, []string{opt})
			checkMarks(t, fx, doc, func(o string) bool { return o == opt || o == "*" })
		})
	}
}

func TestRedactAll(t *testing.T) {
	fx := newFixture(t)
	doc := buildRedacted(t, fx, allOptions)
	checkMarks(t, fx, doc, func(o string) bool { return o != "" })
}

func TestRedactNone(t *testing.T) {
	fx := newFixture(t)
	doc := buildRedacted(t, fx, []string{})
	checkMarks(t, fx, doc, func(o string) bool { return o == "*" })
	for _, k := range []string{`"file_id"`, `"file_unique_id"`, `"key"`} {
		if strings.Contains(doc, k) {
			t.Errorf("%s present with redaction on", k)
		}
	}
	doc = buildRedacted(t, fx, nil)
	checkMarks(t, fx, doc, func(string) bool { return false })
}

func TestRedactAnonymousAdmin(t *testing.T) {
	tr := messageTrace(material.Person{ID: 1087968824, Name: "GroupAnonymousBot", Username: sp("GroupAnonymousBot"), IsBot: true}, "hello")
	tr.Snapshot.Message.SenderChat = &material.Chat{ID: tr.Snapshot.Chat.ID, Type: "supergroup", Title: "Current Group", Username: sp("curgroup")}
	m := lineMap(t, redactLiner("group"), tr)
	sc := m["trace"].(map[string]any)["snapshot"].(map[string]any)["message"].(map[string]any)["sender_chat"].(map[string]any)
	if sc["id"] != 1.0 || sc["title"] != "group_1" || sc["username"] != "group_1" {
		t.Fatalf("sender_chat = %v", sc)
	}
	doc, _ := json.Marshal(m)
	if strings.Contains(string(doc), "1234567") || strings.Contains(string(doc), "Current Group") || strings.Contains(string(doc), "curgroup") {
		t.Fatalf("group leaked: %s", doc)
	}
}

func TestRedactProfiles(t *testing.T) {
	bob := material.Person{ID: 4242, Name: "Bob", Username: sp("bob")}
	tr := messageTrace(bob, "hi")
	tr.Profiles = []records.ProfileUse{{Kind: "sender", Target: "4242", Status: "ok"}}
	k := "key_avatar"
	tr.Images = []records.ImageEntry{
		{ID: "img_msg", Kind: "photo", Owner: "message", Status: "ok"},
		{ID: "img_av", Kind: "sender_avatar", Owner: "sender", FileID: "fid_av", Key: &k, Status: "ok"},
		{ID: "img_cav", Kind: "channel_avatar", Owner: "sender", Status: "ok"},
		{ID: "img_post", Kind: "channel_post", Owner: "sender", Status: "ok"},
	}
	raw, err := material.Render(tr.Snapshot, []string{material.BlockSender, material.BlockMessage}, material.Extra{
		SenderProfile: &material.Profile{Bio: sp("secret bio")},
		BioLinks:      map[string][]material.BioLink{material.BlockSender: {{Text: "@biolink", Profile: &material.RefProfile{Kind: "user", Name: "Ref", About: "ref about"}}}},
		Channel: map[string]*material.ChannelMaterial{material.BlockSender: {Title: "pchan", Username: "pchanuser", Description: "pdesc",
			LatestPost: &material.ChannelPost{Text: "ppost"}}},
		Images: map[string]material.ImageRefs{material.ImageSenderAvatar: {Image: "img_av"}, material.ImageChannelAvatar: {Image: "img_cav"}, material.ImageChannelPost: {Image: "img_post"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	tr.Steps = []records.Step{
		{NodeID: "d", Kind: nodes.KindDecision, Decision: &records.DecisionStep{Material: raw, Images: &records.DecisionImages{Sent: []records.SentImage{{Ref: "1", Image: "img_msg"}, {Ref: "2", Image: "img_av"}, {Ref: "3", Image: "img_post"}}}}},
		{NodeID: "c", Kind: nodes.KindCondition, Condition: &records.ConditionStep{Reads: []records.Read{{Path: "src.sender.bio", Value: "secret bio"}, {Path: "src.sender.personal_channel.title", Value: "pchan"}}}},
	}
	tr.Snapshot.JoinRequest = &material.JoinRequest{Applicant: bob, Bio: "jr secret"}
	l := redactLiner("profiles")
	l.graphs = newGraphCache(fakeVersions(map[int64]blueprint.Graph{0: *readsGraph()}))
	m := lineMap(t, l, tr)
	b, _ := json.Marshal(m)
	doc := string(b)
	for _, s := range []string{"secret bio", "biolink", "ref about", "pchan", "pdesc", "ppost", "img_av", "img_cav", "img_post", "jr secret", `"personal_channel"`, `"avatar"`, `"bio":"secret`} {
		if strings.Contains(doc, s) {
			t.Errorf("%s present", s)
		}
	}
	trm := m["trace"].(map[string]any)
	if p := trm["profiles"].([]any); len(p) != 0 {
		t.Errorf("profiles = %v", p)
	}
	if imgs := trm["images"].([]any); len(imgs) != 1 || imgs[0].(map[string]any)["id"] != "img_msg" {
		t.Errorf("images = %v", imgs)
	}
	sent := trm["steps"].([]any)[0].(map[string]any)["decision"].(map[string]any)["images"].(map[string]any)["sent"].([]any)
	if len(sent) != 1 {
		t.Errorf("sent = %v", sent)
	}
	if jr := trm["snapshot"].(map[string]any)["join_request"].(map[string]any); jr["bio"] != "" {
		t.Errorf("join_request bio = %v", jr["bio"])
	}
	if !strings.Contains(doc, "img_msg") || !strings.Contains(doc, `"name":"Bob"`) {
		t.Errorf("non-profile content lost: %s", doc)
	}

	m = lineMap(t, redactLiner(), tr)
	b, _ = json.Marshal(m)
	for _, s := range []string{"secret bio", "pchan", "img_av", "jr secret"} {
		if !strings.Contains(string(b), s) {
			t.Errorf("%s missing without profiles", s)
		}
	}
}

func gapTrace() records.Trace {
	bob := material.Person{ID: 4242, Name: "Bob", Username: sp("bob")}
	tr := messageTrace(bob, "x")
	tr.Snapshot.Join = &material.Join{Member: bob, Actor: bob, InviteLink: &material.InviteLink{Name: "vip link", Creator: material.Person{ID: 9, Name: "Creator"}}}
	tr.Steps = []records.Step{{NodeID: "c", Kind: nodes.KindCondition, Condition: &records.ConditionStep{Reads: []records.Read{
		{Path: "src.message.link", Value: "https://t.me/c/1234567/50"},
		{Path: "src.message.links", Value: []any{"https://ex.com/a"}},
		{Path: "src.message.mentions", Value: []any{"@carol"}},
		{Path: "j.member_join.invite_link_name", Value: "vip link"},
		{Path: "src.message.id", Value: 50.0},
		{Path: "src.sender.id", Value: 4242.0},
		{Path: "src.sender.name", Value: "Bob"},
	}}}}
	return tr
}

func gapReads(t *testing.T, opts ...string) []any {
	t.Helper()
	l := redactLiner(opts...)
	g := readsGraph()
	g.Nodes = append(g.Nodes, blueprint.GraphNode{ID: "j", Kind: nodes.KindEventSource, Ref: "j", Config: json.RawMessage(`{"event":"member_join"}`)})
	l.graphs = newGraphCache(fakeVersions(map[int64]blueprint.Graph{0: *g}))
	tr := gapTrace()
	m := lineMap(t, l, tr)
	var out []any
	for _, r := range m["trace"].(map[string]any)["steps"].([]any)[0].(map[string]any)["condition"].(map[string]any)["reads"].([]any) {
		out = append(out, r.(map[string]any)["value"])
	}
	return out
}

func TestRedactGapCReads(t *testing.T) {
	g := gapReads(t, "group")
	if g[0] != "https://t.me/group_1/1" || g[4] != 1.0 {
		t.Errorf("group: link %v, id %v", g[0], g[4])
	}
	if l := gapReads(t, "links")[1].([]any); l[0] != "https://link.invalid/1" {
		t.Errorf("links: %v", l)
	}
	if c := gapReads(t, "contacts")[2].([]any); c[0] != "@user_1" {
		t.Errorf("contacts: %v", c)
	}
	if v := gapReads(t, "group")[3]; v != "invite_link_1" {
		t.Errorf("invite link name: %v", v)
	}
	u := gapReads(t, "user_ids", "names")
	if u[5] != 1.0 || u[6] != "user_1" {
		t.Errorf("sender: %v %v", u[5], u[6])
	}
	raw := gapReads(t)
	if raw[0] != "https://t.me/c/1234567/50" || raw[3] != "vip link" || raw[6] != "Bob" {
		t.Errorf("unredacted changed: %v", raw)
	}

	l := redactLiner("group")
	tr := gapTrace()
	tr.Snapshot.Message = nil
	tr.Event = material.EventMemberJoin
	m := lineMap(t, l, tr)
	il := m["trace"].(map[string]any)["snapshot"].(map[string]any)["join"].(map[string]any)["invite_link"].(map[string]any)
	cr := il["creator"].(map[string]any)
	if il["name"] != "invite_link_1" || cr["id"] != 1.0 || cr["name"] != "user_1" {
		t.Errorf("invite link = %v", il)
	}
}

func TestRedactMigratedGroup(t *testing.T) {
	tr := messageTrace(material.Person{ID: 4242, Name: "Bob"}, "old -1001111 new -1009876 and t.me/c/1111/3 t.me/c/9876/4")
	tr.Snapshot.Chat.ID = -1001111
	tr.Steps = []records.Step{{NodeID: "s", Kind: nodes.KindSendMessage, Action: &records.ActionStep{Text: "ids -1001111 -1009876"}}}
	l := redactLiner("group")
	l.group.ChatID = -1009876
	b, _ := json.Marshal(lineMap(t, l, tr))
	for _, s := range []string{"1111", "9876"} {
		if strings.Contains(string(b), s) {
			t.Errorf("%s leaked: %s", s, b)
		}
	}
}

func fr028Trace() records.Trace {
	bob := material.Person{ID: 4242, Name: "Bobert", Username: sp("bobuser")}
	tr := messageTrace(bob, "hello")
	words := "Bobert @bobuser 4242 in Current Group"
	raw, _ := material.Render(material.Snapshot{Event: material.EventMessage, Message: &material.Message{ID: 1, Text: material.OptString(words)}}, []string{material.BlockMessage}, material.Extra{})
	tr.Steps = []records.Step{
		{NodeID: "d", Kind: nodes.KindDecision, Decision: &records.DecisionStep{Material: raw}},
		{NodeID: "c", Kind: nodes.KindCondition, Condition: &records.ConditionStep{Expr: `src.message.text contains "` + words + `"`, Reads: []records.Read{{Path: "src.message.text", Value: words}}}},
		{NodeID: "s", Kind: nodes.KindSendMessage, Action: &records.ActionStep{Text: words}},
	}
	return tr
}

func TestRedactEverywhere(t *testing.T) {
	cases := map[string][]string{"names": {"Bobert", "bobuser"}, "user_ids": {"4242"}, "group": {"Current Group"}}
	for opt, words := range cases {
		l := redactLiner(opt)
		l.graphs = newGraphCache(fakeVersions(map[int64]blueprint.Graph{0: *readsGraph()}))
		b, _ := json.Marshal(lineMap(t, l, fr028Trace()))
		for _, w := range words {
			if strings.Contains(string(b), w) {
				t.Errorf("%s: %q still present", opt, w)
			}
		}
		for other, ws := range cases {
			if other == opt {
				continue
			}
			for _, w := range ws {
				if strings.Count(string(b), w) < 4 {
					t.Errorf("%s: %q changed though %s is not checked", opt, w, other)
				}
			}
		}
	}
}

func TestRedactBlueprintNamesAndLabels(t *testing.T) {
	tr := messageTrace(material.Person{ID: 1, Name: "Bob"}, "x")
	tr.BlueprintName = "Current Group rules"
	tr.Labels = []string{"Current Group ad", "plain"}
	tr.Steps = []records.Step{
		{NodeID: "a", Kind: nodes.KindAddLabels, Name: "tag Current Group", Labels: &records.StepLabels{Added: []string{"Current Group ad"}, Dropped: []string{"plain"}}},
		{NodeID: "r", Kind: nodes.KindRecordSink, Name: "keep", Record: &records.StepRecord{Labels: []string{"Current Group ad", "plain"}}},
	}
	m := lineMap(t, redactLiner("group"), tr)
	b, _ := json.Marshal(m)
	if strings.Contains(string(b), "Current Group") {
		t.Fatalf("group name left: %s", b)
	}
	if m["blueprint"].(map[string]any)["name"] != "group_1 rules" || !slices.Equal(anyStrings(m["labels"]), []string{"group_1 ad", "plain"}) {
		t.Fatalf("top level: %v %v", m["blueprint"], m["labels"])
	}
	trm := m["trace"].(map[string]any)
	steps := trm["steps"].([]any)
	if trm["blueprint_name"] != "group_1 rules" || steps[0].(map[string]any)["name"] != "tag group_1" || steps[1].(map[string]any)["name"] != "keep" {
		t.Fatalf("trace names: %v", trm)
	}
	if !slices.Equal(anyStrings(steps[1].(map[string]any)["record"].(map[string]any)["labels"]), []string{"group_1 ad", "plain"}) {
		t.Fatalf("record labels: %v", steps[1])
	}
}

func anyStrings(v any) []string {
	var out []string
	for _, s := range v.([]any) {
		out = append(out, s.(string))
	}
	return out
}
