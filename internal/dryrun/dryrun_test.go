package dryrun_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/dryrun"
	"github.com/madousho-ai/madoumaki/internal/enrich"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/imaging"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/runner"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

type fakeBlueprints struct{ errs []blueprint.FieldError }

func (f *fakeBlueprints) CheckGraph(context.Context, int64, blueprint.Graph) (blueprint.Validation, error) {
	return blueprint.Validation{Errors: f.errs}, nil
}

func (f *fakeBlueprints) DryRunPerMinute(context.Context) (int, error) { return 10, nil }

type fakeRunner struct{ ins []runner.DryRunInput }

func (f *fakeRunner) DryRun(_ context.Context, in runner.DryRunInput) records.Trace {
	f.ins = append(f.ins, in)
	return records.Trace{Trigger: records.TriggerDryRun}
}

type groupImage struct {
	group int64
	key   string
}

type fakeImages map[groupImage][]byte

func (f fakeImages) Read(_ context.Context, groupID int64, key string) ([]byte, error) {
	if b, ok := f[groupImage{groupID, key}]; ok {
		return b, nil
	}
	return nil, errors.New("gone")
}

type env struct {
	db     *gorm.DB
	mr     *miniredis.Miniredis
	kv     *kv.Store
	recs   *records.Service
	bps    *fakeBlueprints
	run    *fakeRunner
	svc    *dryrun.Service
	group  *store.Group
	other  *store.Group
	bp     *store.Blueprint
	joinBP *store.Blueprint
	otherB *store.Blueprint
	imgs   fakeImages
}

func newEnv(t *testing.T) *env {
	t.Helper()
	db := testutil.OpenTestDB(t)
	mr := miniredis.RunT(t)
	c := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = c.Close() })
	e := &env{db: db, mr: mr, kv: kv.NewStore(c), bps: &fakeBlueprints{}, run: &fakeRunner{}, imgs: fakeImages{}}
	e.recs = records.New(records.Options{DB: db, KV: e.kv})
	e.group = e.addGroup(t, -1001)
	e.other = e.addGroup(t, -1002)
	e.bp = e.addBP(t, e.group, material.EventMessage)
	e.joinBP = e.addBP(t, e.group, material.EventMemberJoin)
	e.otherB = e.addBP(t, e.other, material.EventMessage)
	e.svc = dryrun.New(dryrun.Options{DB: db, KV: e.kv, Blueprints: e.bps, Records: e.recs, Images: e.imgs, Runner: e.run, BotID: 123456})
	return e
}

func (e *env) addGroup(t *testing.T, chat int64) *store.Group {
	g := &store.Group{ChatID: chat, Title: "G", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now()}
	if err := e.db.Create(g).Error; err != nil {
		t.Fatal(err)
	}
	return g
}

func (e *env) addBP(t *testing.T, g *store.Group, event string) *store.Blueprint {
	f := &store.BlueprintFolder{GroupID: g.ID, Name: "f" + event, Position: 1, Enabled: true, CreatedBy: 1}
	if err := e.db.Create(f).Error; err != nil {
		t.Fatal(err)
	}
	b := &store.Blueprint{GroupID: g.ID, FolderID: f.ID, Position: 1, Name: "b" + event, Event: event, Enabled: true,
		OnFailure: store.OnFailureContinue, CurrentVersion: 1, SourceConfig: "{}", CreatedBy: 1}
	if err := e.db.Omit("Group", "Folder").Create(b).Error; err != nil {
		t.Fatal(err)
	}
	gj, _ := json.Marshal(graphFor(event))
	v := &store.BlueprintVersion{BlueprintID: b.ID, GroupID: g.ID, Version: 1, Graph: string(gj), SavedBy: 1, SavedAt: time.Now()}
	if err := e.db.Omit("Group").Create(v).Error; err != nil {
		t.Fatal(err)
	}
	return b
}

func graphFor(event string) blueprint.Graph {
	raw, _ := json.Marshal(nodes.DefaultSourceConfig(event))
	return blueprint.Graph{Schema: blueprint.GraphSchemaVersion, Nodes: []blueprint.GraphNode{{ID: "src", Kind: nodes.KindEventSource, Ref: "src", Config: raw}}}
}

func msgSnapshot(chat int64) material.Snapshot {
	return material.Snapshot{V: material.SchemaVersion, Event: material.EventMessage, Chat: material.Chat{ID: chat, Type: "supergroup"},
		Message: &material.Message{ID: 5, Text: "hi", From: &material.Person{ID: 9, Name: "A"}}}
}

func (e *env) writeRecord(t *testing.T, g *store.Group, b *store.Blueprint, images []records.ImageEntry) int64 {
	t.Helper()
	var v store.BlueprintVersion
	if err := e.db.First(&v, "blueprint_id = ?", b.ID).Error; err != nil {
		t.Fatal(err)
	}
	rec := "r"
	tr := records.Trace{V: records.TraceVersion, ID: "t-" + b.Name, TaskID: "t", GroupID: g.ID, BlueprintID: b.ID, BlueprintName: b.Name,
		VersionID: v.ID, Version: 1, Event: material.EventMessage, Trigger: records.TriggerAuto, StartedAt: time.Now().UTC(),
		Outcome: records.OutcomeEnded, Recorded: &rec, Snapshot: msgSnapshot(g.ChatID), Profiles: []records.ProfileUse{}, Steps: []records.Step{}, Images: images}
	if err := e.recs.WriteRecord(context.Background(), tr); err != nil {
		t.Fatal(err)
	}
	var row store.ExecutionRecord
	if err := e.db.Order("id desc").First(&row, "group_id = ?", g.ID).Error; err != nil {
		t.Fatal(err)
	}
	return row.ID
}

func (e *env) count(t *testing.T) string {
	t.Helper()
	v, _ := e.mr.Get(kv.DryRateKey(e.group.ID))
	return v
}

func reason(err error) string {
	var de *dryrun.Error
	var be *blueprint.OpError
	var fe *dryrun.FormError
	switch {
	case errors.As(err, &de):
		return de.Reason
	case errors.As(err, &be):
		return be.Reason
	case errors.As(err, &fe):
		return dryrun.ReasonSampleInvalid
	case err == nil:
		return ""
	}
	return err.Error()
}

func form() dryrun.Sample {
	return dryrun.Sample{FormEvent: material.EventMessage, Form: &dryrun.Form{Message: &dryrun.FormMessage{Text: "hi"}, Sender: &dryrun.FormPerson{Name: "A", Bio: "代发"}}}
}

func TestRunOrder(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	g := graphFor(material.EventMessage)

	e.bps.errs = []blueprint.FieldError{{Field: "nodes/x", Code: "cycle"}}
	if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, g, form(), nil); reason(err) != blueprint.ReasonGraphInvalid {
		t.Fatalf("graph: %v", err)
	}
	if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, g, form(), [][]byte{make([]byte, dryrun.MaxUploadBytes+1)}); reason(err) != blueprint.ReasonGraphInvalid {
		t.Fatalf("graph with big image: %v", err)
	}
	e.bps.errs = nil
	var fe *dryrun.FormError
	if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, g, form(), [][]byte{{1}, make([]byte, dryrun.MaxUploadBytes+1)}); !errors.As(err, &fe) || len(fe.Fields) != 1 || fe.Fields[0].Field != "images[1]" || fe.Fields[0].Code != "too_large" {
		t.Fatalf("big image: %v", err)
	}
	bads := map[string]dryrun.Sample{
		dryrun.ReasonSampleNotFound:      {RecordID: new(int64(9999))},
		dryrun.ReasonSampleEventMismatch: {FormEvent: material.EventMemberJoin, Form: &dryrun.Form{Member: &dryrun.FormPerson{Name: "A"}, Method: material.JoinBySelf}},
		dryrun.ReasonSampleInvalid:       {FormEvent: material.EventMessage, Form: &dryrun.Form{Message: &dryrun.FormMessage{}}},
	}
	for want, s := range bads {
		if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, g, s, nil); reason(err) != want {
			t.Fatalf("%s: %v", want, err)
		}
	}
	if c := e.count(t); c != "" || len(e.run.ins) != 0 {
		t.Fatalf("counted %q runs %d", c, len(e.run.ins))
	}
	for i := range 10 {
		if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, g, form(), nil); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
	}
	_, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, g, form(), nil)
	var de *dryrun.Error
	if !errors.As(err, &de) || de.Reason != dryrun.ReasonRateLimited || de.RetryAfter <= 0 {
		t.Fatalf("11th: %v", err)
	}
	e.mr.Close()
	if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, g, form(), nil); reason(err) != dryrun.ReasonUnavailable {
		t.Fatalf("down: %v", err)
	}
}

func TestSampleOwnership(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	g := graphFor(material.EventMessage)
	otherRec := e.writeRecord(t, e.other, e.otherB, nil)
	if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, g, dryrun.Sample{RecordID: &otherRec}, nil); reason(err) != dryrun.ReasonSampleNotFound {
		t.Fatalf("other group record: %v", err)
	}
	tr := records.Trace{V: records.TraceVersion, ID: "x-1", GroupID: e.group.ID, BlueprintID: e.joinBP.ID, Outcome: records.OutcomeFailed,
		Snapshot: msgSnapshot(e.group.ChatID), Profiles: []records.ProfileUse{}, Steps: []records.Step{}}
	if err := e.recs.WriteTrace(ctx, tr, records.KeptForFailed); err != nil {
		t.Fatal(err)
	}
	id := tr.ID
	if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, g, dryrun.Sample{TraceID: &id}, nil); reason(err) != dryrun.ReasonSampleNotFound {
		t.Fatalf("other blueprint trace: %v", err)
	}
	if _, err := e.svc.Run(ctx, e.group.ID, e.joinBP.ID, ownerSaver, graphFor(material.EventMemberJoin), dryrun.Sample{TraceID: &id}, nil); reason(err) != dryrun.ReasonSampleEventMismatch {
		t.Fatalf("join graph with message sample: %v", err)
	}
	own := e.writeRecord(t, e.group, e.bp, nil)
	if _, err := e.svc.Run(ctx, e.group.ID, e.joinBP.ID, ownerSaver, graphFor(material.EventMemberJoin), dryrun.Sample{RecordID: &own}, nil); reason(err) != dryrun.ReasonSampleNotFound {
		t.Fatalf("record of another blueprint: %v", err)
	}
	if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, g, dryrun.Sample{RecordID: &own}, nil); err != nil {
		t.Fatal(err)
	}
	if got := e.run.ins[0]; got.Snapshot.Message == nil || got.Blueprint.ID != e.bp.ID || got.Group.ID != e.group.ID || got.Graph == nil || got.BotID != 123456 {
		t.Fatalf("input %+v", got)
	}
}

func TestStoredImagesSeeded(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	k1, k2, k3, first, last := "U1", "U2", "U3", "UG-first", "UG-last"
	w := 10
	entries := []records.ImageEntry{
		{ID: "i1", Kind: material.KindPhoto, Owner: records.ImageOwnerMessage, FileID: "F1", FileUniqueID: "U1", Width: &w, Height: &w, Key: &k1, Status: enrich.StatusImageOK, Stored: true},
		{ID: "i2", Kind: material.KindPhoto, Owner: records.ImageOwnerMessage, FileID: "F2", FileUniqueID: "U2", Key: &k2, Status: enrich.StatusImageOK, Stored: true},
		{ID: "i3", Kind: material.KindPhoto, Owner: records.ImageOwnerMessage, FileID: "F3", FileUniqueID: "U3", Key: &k3, Status: enrich.StatusImageOK, Stored: false},
		{ID: "i4", Kind: material.KindGIFFirst, Owner: records.ImageOwnerMessage, FileID: "G", FileUniqueID: "UG", Key: &first, Status: enrich.StatusImageOK, Stored: true},
		{ID: "i5", Kind: material.KindGIFLast, Owner: records.ImageOwnerMessage, FileID: "G", FileUniqueID: "UG", Key: &last, Status: enrich.StatusImageOK, Stored: true},
		{ID: "i6", Kind: material.KindPhoto, Owner: records.ImageOwnerMessage, FileID: "F4", FileUniqueID: "U4", Status: enrich.StatusImageOK, Stored: true},
	}
	for key, body := range map[string]string{k1: "png-a", k3: "png-3", first: "png-f", last: "png-c"} {
		e.imgs[groupImage{e.group.ID, key}] = []byte(body)
	}
	e.imgs[groupImage{e.other.ID, k2}] = []byte("png-b")
	id := e.writeRecord(t, e.group, e.bp, entries)
	if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, graphFor(material.EventMessage), dryrun.Sample{RecordID: &id}, nil); err != nil {
		t.Fatal(err)
	}
	seed := e.run.ins[0].Seed
	if len(seed.Images) != 2 || len(seed.Images["U1"]) != 1 {
		t.Fatalf("seed %+v", seed.Images)
	}
	gif := seed.Images["UG"]
	if len(gif) != 2 || gif[0].Kind != material.KindGIFFirst || string(gif[0].Image.PNG) != "png-f" || gif[0].Key != first || gif[1].Key != last || gif[1].Kind != material.KindGIFLast || string(gif[1].Image.PNG) != "png-c" {
		t.Fatalf("UG %+v", gif)
	}
	r := seed.Images["U1"][0]
	if r.Image == nil || string(r.Image.PNG) != "png-a" || r.Key != k1 || r.Image.Width != 10 || r.Status != enrich.StatusImageOK {
		t.Fatalf("U1 %+v", r)
	}
	otherRec := e.writeRecord(t, e.other, e.otherB, entries)
	if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, graphFor(material.EventMessage), dryrun.Sample{RecordID: &otherRec}, nil); reason(err) != dryrun.ReasonSampleNotFound {
		t.Fatalf("other group record: %v", err)
	}
}

func TestFormSeedAndBadUpload(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, graphFor(material.EventMessage), form(), [][]byte{[]byte("not an image")}); err != nil {
		t.Fatal(err)
	}
	in := e.run.ins[0]
	if in.Seed.Bios[0] != "代发" {
		t.Fatalf("bios %+v", in.Seed.Bios)
	}
	rs := in.Seed.Images["upload:0"]
	if len(rs) != 1 {
		t.Fatalf("upload %+v", rs)
	}
	r := rs[0]
	if r.Image != nil || r.Status != string(imaging.StatusDecodeFailed) {
		t.Fatalf("upload %+v", r)
	}
	if in.Snapshot.Chat.ID != e.group.ChatID || len(in.Snapshot.Message.Media) != 1 {
		t.Fatalf("snapshot %+v", in.Snapshot)
	}
	if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, graphFor(material.EventMessage), dryrun.Sample{RecordID: new(int64(1))}, [][]byte{{1}}); reason(err) != dryrun.ReasonSampleInvalid {
		t.Fatalf("images with record: %v", err)
	}
}

var (
	ownerSaver = blueprint.SaverInfo{AdminType: store.AdminTypeOwner}
	adminSaver = blueprint.SaverInfo{AdminType: store.AdminTypeAdmin}
)

func withSend(g blueprint.Graph, ids ...string) blueprint.Graph {
	for _, id := range ids {
		g.Nodes = append(g.Nodes, blueprint.GraphNode{ID: id, Kind: nodes.KindSendMessage, Ref: id, Name: id,
			Config: json.RawMessage(`{"text":"hi","mention_admins":false,"mentions":[],"delete_after":0}`)})
	}
	return g
}

func (e *env) setVersion(t *testing.T, g blueprint.Graph, pending string) {
	t.Helper()
	gj, _ := json.Marshal(g)
	if err := e.db.Model(&store.BlueprintVersion{}).Where("blueprint_id = ? AND version = 1", e.bp.ID).
		Updates(map[string]any{"graph": string(gj), "pending_send_nodes": pending}).Error; err != nil {
		t.Fatal(err)
	}
}

func TestRunPendingByCaller(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	base := graphFor(material.EventMessage)
	e.setVersion(t, withSend(base, "old", "held"), `["held"]`)
	next := withSend(base, "old", "held", "new")
	cases := []struct {
		name  string
		saver blueprint.SaverInfo
		on    bool
		want  []string
	}{
		{"owner", ownerSaver, false, []string{"held"}},
		{"admin held", adminSaver, false, []string{"held", "new"}},
		{"admin free", adminSaver, true, []string{"held"}},
	}
	for _, c := range cases {
		if err := e.db.Model(&store.Group{}).Where("id = ?", e.group.ID).Update("send_nodes_delegation", c.on).Error; err != nil {
			t.Fatal(err)
		}
		e.run.ins = nil
		if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, c.saver, next, form(), nil); err != nil {
			t.Fatal(err)
		}
		if len(e.run.ins) != 1 || !reflect.DeepEqual(e.run.ins[0].Pending, c.want) {
			t.Fatalf("%s: pending %v", c.name, e.run.ins)
		}
	}

	if err := e.db.Model(&store.Group{}).Where("id = ?", e.group.ID).Update("send_nodes_delegation", false).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.db.Where("blueprint_id = ?", e.bp.ID).Delete(&store.BlueprintVersion{}).Error; err != nil {
		t.Fatal(err)
	}
	e.run.ins = nil
	if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, adminSaver, next, form(), nil); err != nil {
		t.Fatal(err)
	}
	if len(e.run.ins) != 1 || !reflect.DeepEqual(e.run.ins[0].Pending, []string{"held", "new", "old"}) {
		t.Fatalf("never saved: pending %v", e.run.ins)
	}
}

type fixedService struct{ bot int64 }

func (f fixedService) ServiceState(context.Context, *store.Group) (groups.ServiceState, error) {
	return groups.ServiceState{BotID: f.bot, Serving: f.bot != 0}, nil
}

func TestSampleBot(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	g := graphFor(material.EventMessage)
	tr := records.Trace{V: records.TraceVersion, ID: "x-bot", GroupID: e.group.ID, BlueprintID: e.bp.ID, Outcome: records.OutcomeFailed,
		Snapshot: msgSnapshot(e.group.ChatID), Profiles: []records.ProfileUse{}, Steps: []records.Step{}, Bot: &records.TraceBot{ID: 777}}
	if err := e.recs.WriteTrace(ctx, tr, records.KeptForFailed); err != nil {
		t.Fatal(err)
	}
	id := tr.ID
	if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, g, dryrun.Sample{TraceID: &id}, nil); err != nil {
		t.Fatal(err)
	}
	for _, bot := range []int64{555, 0} {
		svc := dryrun.New(dryrun.Options{DB: e.db, KV: e.kv, Blueprints: e.bps, Records: e.recs, Images: e.imgs, Runner: e.run, BotID: 123456, Groups: fixedService{bot}})
		e.mr.FlushAll()
		if _, err := svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, g, form(), nil); err != nil {
			t.Fatal(err)
		}
	}
	var got []int64
	for _, in := range e.run.ins {
		got = append(got, in.BotID)
	}
	if !reflect.DeepEqual(got, []int64{777, 555, 0}) {
		t.Fatalf("bots %v", got)
	}
}

func TestRunAt(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	g := graphFor(material.EventMessage)
	id := e.writeRecord(t, e.group, e.bp, nil)
	_, stored, err := e.recs.GetRecord(ctx, e.group.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, g, dryrun.Sample{RecordID: &id}, nil); err != nil {
		t.Fatal(err)
	}
	at := int64(1700000000)
	if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, g, dryrun.Sample{RecordID: &id, RunAt: &at}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Run(ctx, e.group.ID, e.bp.ID, ownerSaver, g, form(), nil); err != nil {
		t.Fatal(err)
	}
	if got := []int64{e.run.ins[0].RunAt, e.run.ins[1].RunAt, e.run.ins[2].RunAt}; got[0] != stored.StartedAt.Unix() || got[1] != at || got[2] != 0 {
		t.Fatalf("run_at %v, stored %v", got, stored.StartedAt)
	}
}
