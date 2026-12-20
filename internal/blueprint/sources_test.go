package blueprint_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/testdb"
)

func seedGroup(t *testing.T, db *gorm.DB, chatID int64) *store.Group {
	t.Helper()
	g := &store.Group{ChatID: chatID, Title: "G", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now()}
	if err := db.Create(g).Error; err != nil {
		t.Fatal(err)
	}
	return g
}

func seedFolder(t *testing.T, db *gorm.DB, groupID int64, name string, pos int, enabled bool) *store.BlueprintFolder {
	t.Helper()
	f := &store.BlueprintFolder{GroupID: groupID, Name: name, Position: pos, Enabled: true, CreatedBy: 1}
	if err := db.Create(f).Error; err != nil {
		t.Fatal(err)
	}
	if !enabled {
		if err := db.Model(f).Select("enabled").Updates(&store.BlueprintFolder{Enabled: false}).Error; err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func seedBlueprint(t *testing.T, db *gorm.DB, f *store.BlueprintFolder, name string, pos int, enabled bool, src nodes.EventSourceConfig) int64 {
	t.Helper()
	raw, err := json.Marshal(src)
	if err != nil {
		t.Fatal(err)
	}
	b := &store.Blueprint{GroupID: f.GroupID, FolderID: f.ID, Position: pos, Name: name, Event: src.Event, Enabled: enabled, CurrentVersion: 1, SourceConfig: string(raw), CreatedBy: 1}
	if err := db.Create(b).Error; err != nil {
		t.Fatal(err)
	}
	return b.ID
}

func TestCandidates(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	g := seedGroup(t, db, -100)
	other := seedGroup(t, db, -200)
	on := seedFolder(t, db, g.ID, "on", 1, true)
	first := seedFolder(t, db, g.ID, "first", 0, true)
	off := seedFolder(t, db, g.ID, "off", 2, false)
	otherF := seedFolder(t, db, other.ID, "x", 0, true)

	msg := nodes.DefaultSourceConfig(nodes.EventMessage)
	msg.Edits = true
	msg.Exclude.AddedByAdmins = false
	b1 := seedBlueprint(t, db, on, "b1", 0, true, msg)
	b0 := seedBlueprint(t, db, first, "b0", 0, true, nodes.DefaultSourceConfig(nodes.EventMessage))
	seedBlueprint(t, db, on, "disabled", 1, false, msg)
	seedBlueprint(t, db, off, "in_off", 0, true, msg)
	seedBlueprint(t, db, on, "join", 2, true, nodes.DefaultSourceConfig(nodes.EventMemberJoin))
	seedBlueprint(t, db, otherF, "other", 0, true, msg)

	got, err := blueprint.Candidates(ctx, db, g.ID, nodes.EventMessage)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].BlueprintID != b0 || got[1].BlueprintID != b1 {
		t.Fatalf("candidates = %+v", got)
	}
	if got[1].SourceConfig != msg {
		t.Fatalf("config = %+v, want %+v", got[1].SourceConfig, msg)
	}
	joins, err := blueprint.Candidates(ctx, db, g.ID, nodes.EventMemberJoin)
	if err != nil || len(joins) != 1 || joins[0].SourceConfig.Event != nodes.EventMemberJoin {
		t.Fatalf("join candidates = %+v, %v", joins, err)
	}
}

func TestExcluded(t *testing.T) {
	all := nodes.DefaultSourceConfig(nodes.EventMessage)
	none := nodes.EventSourceConfig{Event: nodes.EventMessage, Edits: true}
	mf := func(admin, bot, fwd bool) nodes.Facts {
		return nodes.Facts{Message: &nodes.MessageFacts{SenderIsAdmin: admin, SenderIsBot: bot, AutomaticForward: fwd}}
	}
	join := nodes.DefaultSourceConfig(nodes.EventMemberJoin)
	jf := func(bot, added bool) nodes.Facts {
		return nodes.Facts{Join: &nodes.JoinFacts{MemberIsBot: bot, AddedByAdmin: added}}
	}
	only := func(f func(*nodes.Exclude)) nodes.EventSourceConfig {
		c := none
		f(&c.Exclude)
		return c
	}
	cases := []struct {
		name   string
		src    nodes.EventSourceConfig
		facts  nodes.Facts
		edited bool
		want   bool
	}{
		{"plain", all, mf(false, false, false), false, false},
		{"admin on", all, mf(true, false, false), false, true},
		{"admin off", none, mf(true, false, false), false, false},
		{"admin only", only(func(e *nodes.Exclude) { e.Admins = true }), mf(false, true, true), false, false},
		{"bot on", all, mf(false, true, false), false, true},
		{"bot off", none, mf(false, true, false), false, false},
		{"bot only", only(func(e *nodes.Exclude) { e.Bots = true }), mf(false, true, false), false, true},
		{"forward on", all, mf(false, false, true), false, true},
		{"forward off", none, mf(false, false, true), false, false},
		{"forward only", only(func(e *nodes.Exclude) { e.ChannelForwards = true }), mf(false, false, true), false, true},
		{"edit without edits", all, mf(false, false, false), true, true},
		{"edit with edits", none, mf(false, false, false), true, false},
		{"join plain", join, jf(false, false), false, false},
		{"join bot", join, jf(true, false), false, true},
		{"join added", join, jf(false, true), false, true},
		{"join off", nodes.EventSourceConfig{Event: nodes.EventMemberJoin}, jf(true, true), false, false},
		{"join request", nodes.DefaultSourceConfig(nodes.EventJoinRequest), nodes.Facts{}, false, false},
		{"join request with stray switches", nodes.EventSourceConfig{Event: nodes.EventJoinRequest, Exclude: nodes.Exclude{Bots: true, Admins: true}}, mf(true, true, true), true, false},
	}
	for _, c := range cases {
		if got := blueprint.Excluded(c.src, c.facts, c.edited); got != c.want {
			t.Errorf("%s: Excluded = %v, want %v", c.name, got, c.want)
		}
	}
}
