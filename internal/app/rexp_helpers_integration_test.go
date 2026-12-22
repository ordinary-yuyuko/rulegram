//go:build integration

package app_test

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/actions"
	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/imaging"
	"github.com/ordinary-yuyuko/rulegram/internal/recordexports"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

const (
	rxUpstreamName = "rx-upstream-q7Lz"
	rxModel        = "rx-model-Z9kw"
	rxRecipient    = "rx-recipient-Pm3"
	rxImageKey     = "rxImageKey_Abc123"
)

type rxEnv struct {
	*m8bEnv
	dir string
}

func rxStart(t *testing.T, chat int64, tune func(*testutil.AppOptions)) *rxEnv {
	t.Helper()
	e := &rxEnv{}
	var clk func() time.Time
	m := m8bStart(t, chat, func(o *testutil.AppOptions) {
		if tune != nil {
			tune(o)
		}
		prevCfg := o.Configure
		o.Configure = func(c *config.Config) {
			if prevCfg != nil {
				prevCfg(c)
			}
			if b, ok := c.Exports.Backends[c.Exports.Backend]; ok {
				e.dir = b.Dir
			}
		}
		prevTune := o.TuneRecordExports
		o.TuneRecordExports = func(r *recordexports.Options) {
			r.Clock = func() time.Time { return clk() }
			if prevTune != nil {
				prevTune(r)
			}
		}
	})
	clk = m.clk.Now
	e.m8bEnv = m
	err := e.RecordExports.SetSettings(context.Background(), recordexports.Settings{WindowStart: "00:00", WindowEnd: "00:00",
		Concurrency: 4, BatchGapMinutes: 0, LimitCount: -1, LimitPeriod: "day", TTLDays: 7, MaxBytes: 104857600}, 1)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func rxTrace(gid, bp, vid int64, at time.Time, withImage bool) records.Trace {
	yes := true
	key := rxImageKey
	tr := records.Trace{
		V: records.TraceVersion, ID: "rx-" + gcIDs(bp), TaskID: "rx", GroupID: gid, BlueprintID: bp, BlueprintName: "rx", VersionID: vid, Version: 1,
		Event: store.EventMessage, Trigger: records.TriggerAuto, StartedAt: at, Outcome: records.OutcomeEnded, Labels: []string{},
		Steps: []records.Step{
			{NodeID: "d1", Kind: "decision", Name: "d", StartedAt: at, Status: records.StatusOK, Decision: &records.DecisionStep{
				LLMUpstream: &records.LLMUpstreamRef{Kind: "platform", ID: 1, Name: rxUpstreamName}, Model: rxModel, KeyType: "platform",
				Requests: 1, Material: json.RawMessage("null"), Response: json.RawMessage("null"),
				Answers: map[string]records.Answer{"q1": {Yes: &yes}}, Missing: []records.Missing{},
			}},
			{NodeID: "a1", Kind: "action", Name: "dm", StartedAt: at, Status: records.StatusOK, Action: &records.ActionStep{
				Action: "dm_admins", Result: "ok", Reads: []records.Read{}, Mentions: []records.ActionMention{},
				Recipients: []records.ActionRecipient{{ID: groupOwnerID, Name: rxRecipient, Result: "ok"}},
			}},
			{NodeID: "a2", Kind: "action", Name: "send", StartedAt: at, Status: records.StatusOK, Action: &records.ActionStep{
				Action: "send_message", Result: "ok", Text: "hi", Reads: []records.Read{}, Recipients: []records.ActionRecipient{},
				Mentions: []records.ActionMention{
					{ID: 501, Name: "rx-event", Source: actions.MentionEvent},
					{ID: groupAdminID, Name: "rx-admin", Source: actions.MentionAdmins},
					{ID: 503, Name: "rx-fixed", Username: "rxfixed", Source: actions.MentionFixed},
				},
			}},
		},
	}
	if withImage {
		w, h, n := 1, 1, int64(len(rxPNG))
		tr.Images = []records.ImageEntry{{ID: "i1", Kind: "photo", Owner: records.ImageOwnerMessage, FileID: "rx-file", FileUniqueID: rxImageKey,
			Width: &w, Height: &h, Bytes: &n, Key: &key, Status: records.StatusOK, Stored: true}}
	}
	return tr
}

var rxPNG = []byte("\x89PNG\r\n\x1a\nrx-image-bytes")

func (e *rxEnv) rxRecord(t *testing.T, gid, bp, vid int64, withImage bool) int64 {
	t.Helper()
	ctx := context.Background()
	at := e.clk.Now()
	b, err := json.Marshal(rxTrace(gid, bp, vid, at, withImage))
	if err != nil {
		t.Fatal(err)
	}
	r := store.ExecutionRecord{CreatedAt: at, GroupID: gid, BlueprintID: bp, BlueprintName: "rx", VersionID: vid, Event: store.EventMessage,
		Trigger: "auto", TaskID: "rx", Summary: `{"excerpt":"x","answers":[]}`, Trace: string(b)}
	if err := store.InsertRecord(ctx, e.DB, &r); err != nil {
		t.Fatal(err)
	}
	if withImage {
		if err := e.Images.Put(ctx, rxImageKey, imaging.Image{PNG: rxPNG, Width: 1, Height: 1}, false); err != nil {
			t.Fatal(err)
		}
		if err := store.InsertImageRefs(ctx, e.DB, []store.ImageRef{{GroupID: gid, Key: rxImageKey, Strong: true, RecordID: &r.ID}}); err != nil {
			t.Fatal(err)
		}
	}
	return r.ID
}

func (e *rxEnv) rxSubmit(t *testing.T, gid int64, in recordexports.SubmitInput) recordexports.Export {
	t.Helper()
	if in.Limit.Mode == "" {
		in.Limit.Mode = "all"
	}
	ex, err := e.RecordExports.Submit(context.Background(), gid, recordexports.Submitter{ID: groupOwnerID, Name: "owner"}, in, nil)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	return ex
}

func (e *rxEnv) rxRunBatch(t *testing.T) {
	t.Helper()
	if err := e.RecordExports.RunBatch(context.Background()); err != nil {
		t.Fatalf("run batch: %v", err)
	}
}

func (e *rxEnv) rxClean(t *testing.T) {
	t.Helper()
	if err := e.RecordExports.Clean(context.Background()); err != nil {
		t.Fatalf("clean: %v", err)
	}
}

func (e *rxEnv) rxExport(t *testing.T, id int64) store.RecordExport {
	t.Helper()
	var r store.RecordExport
	if err := e.DB.Take(&r, id).Error; err != nil {
		t.Fatal(err)
	}
	return r
}

func (e *rxEnv) rxFiles(t *testing.T) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(e.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(e.dir, p)
		out = append(out, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

func (e *rxEnv) rxObject(r store.RecordExport, attempt int) string {
	return r.ObjectToken + "/" + gcIDs(int64(attempt)) + ".zip"
}

type rxPack struct {
	lines    []map[string]any
	manifest map[string]any
	files    map[string][]byte
}

func (e *rxEnv) rxUnzip(t *testing.T, object string) rxPack {
	t.Helper()
	zr, err := zip.OpenReader(filepath.Join(e.dir, filepath.FromSlash(object)))
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	p := rxPack{files: map[string][]byte{}}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		p.files[f.Name] = b
	}
	if err := json.Unmarshal(p.files["manifest.json"], &p.manifest); err != nil {
		t.Fatalf("manifest.json: %v", err)
	}
	for name, b := range p.files {
		if filepath.Ext(name) != ".jsonl" {
			continue
		}
		sc := bufio.NewScanner(bytes.NewReader(b))
		sc.Buffer(make([]byte, 1<<20), 64<<20)
		for sc.Scan() {
			var m map[string]any
			if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			p.lines = append(p.lines, m)
		}
	}
	return p
}
