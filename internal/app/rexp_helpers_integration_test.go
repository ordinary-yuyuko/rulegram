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
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	tmp string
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
			e.tmp = c.Exports.TempDir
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

type rxRec struct {
	gid, bp, vid int64
	at           time.Time
	event        string
	labels       []string
	images       []string
}

func rxTrace(r rxRec) records.Trace {
	yes := true
	labels := r.labels
	if labels == nil {
		labels = []string{}
	}
	tr := records.Trace{
		V: records.TraceVersion, ID: "rx-" + gcIDs(r.bp), TaskID: "rx", GroupID: r.gid, BlueprintID: r.bp, BlueprintName: "rx", VersionID: r.vid, Version: 1,
		Event: r.event, Trigger: records.TriggerAuto, StartedAt: r.at, Outcome: records.OutcomeEnded, Labels: labels,
		Steps: []records.Step{
			{NodeID: "d1", Kind: "decision", Name: "d", StartedAt: r.at, Status: records.StatusOK, Decision: &records.DecisionStep{
				LLMUpstream: &records.LLMUpstreamRef{Kind: "platform", ID: 1, Name: rxUpstreamName}, Model: rxModel, KeyType: "platform",
				Requests: 1, Material: json.RawMessage("null"), Response: json.RawMessage("null"),
				Answers: map[string]records.Answer{"q1": {Yes: &yes}}, Missing: []records.Missing{},
			}},
			{NodeID: "a1", Kind: "dm_admins", Name: "dm", StartedAt: r.at, Status: records.StatusOK, Action: &records.ActionStep{
				Action: "dm_admins", Result: "ok", Reads: []records.Read{}, Mentions: []records.ActionMention{},
				Recipients: []records.ActionRecipient{{ID: groupOwnerID, Name: rxRecipient, Result: "ok"}},
			}},
			{NodeID: "a2", Kind: "send_message", Name: "send", StartedAt: r.at, Status: records.StatusOK, Action: &records.ActionStep{
				Action: "send_message", Result: "ok", Text: "hi", Reads: []records.Read{}, Recipients: []records.ActionRecipient{},
				Mentions: []records.ActionMention{
					{ID: 501, Name: rxEventMention, Source: actions.MentionEvent},
					{ID: groupAdminID, Name: rxAdminMention, Source: actions.MentionAdmins},
					{ID: 503, Name: rxFixedMention, Username: "rxfixeduser", Source: actions.MentionFixed},
				},
			}},
		},
	}
	for i, k := range r.images {
		w, h, n := 1, 1, int64(len(rxPNG))
		key := k
		tr.Images = append(tr.Images, records.ImageEntry{ID: "i" + gcIDs(int64(i)), Kind: "photo", Owner: records.ImageOwnerMessage, FileID: "rx-file",
			FileUniqueID: k, Width: &w, Height: &h, Bytes: &n, Key: &key, Status: records.StatusOK, Stored: true})
	}
	return tr
}

const (
	rxEventMention = "rx-event-mention"
	rxAdminMention = "rx-admin-mention"
	rxFixedMention = "rx-fixed-mention"
)

var rxPNG = []byte("\x89PNG\r\n\x1a\nrx-image-bytes")

func (e *rxEnv) rxRecord(t *testing.T, gid, bp, vid int64, withImage bool) int64 {
	t.Helper()
	r := rxRec{gid: gid, bp: bp, vid: vid, at: e.clk.Now(), event: store.EventMessage}
	if withImage {
		r.images = []string{rxImageKey}
	}
	return e.rxRecordWith(t, r)
}

func (e *rxEnv) rxRecordWith(t *testing.T, rr rxRec) int64 {
	t.Helper()
	ctx := context.Background()
	if rr.event == "" {
		rr.event = store.EventMessage
	}
	if rr.at.IsZero() {
		rr.at = e.clk.Now()
	}
	b, err := json.Marshal(rxTrace(rr))
	if err != nil {
		t.Fatal(err)
	}
	r := store.ExecutionRecord{CreatedAt: rr.at, GroupID: rr.gid, BlueprintID: rr.bp, BlueprintName: "rx", VersionID: rr.vid, Event: rr.event,
		Trigger: "auto", TaskID: "rx", Summary: `{"excerpt":"x","answers":[]}`, Trace: string(b)}
	if err := store.InsertRecord(ctx, e.DB, &r); err != nil {
		t.Fatal(err)
	}
	if err := store.InsertRecordLabels(ctx, e.DB, r.ID, rr.gid, rr.labels); err != nil {
		t.Fatal(err)
	}
	for _, k := range rr.images {
		if err := e.Images.Put(ctx, k, imaging.Image{PNG: rxPNG, Width: 1, Height: 1}, false); err != nil {
			t.Fatal(err)
		}
		if err := store.InsertImageRefs(ctx, e.DB, []store.ImageRef{{GroupID: rr.gid, Key: k, Strong: true, RecordID: &r.ID}}); err != nil {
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
	b, err := os.ReadFile(filepath.Join(e.dir, filepath.FromSlash(object)))
	if err != nil {
		t.Fatal(err)
	}
	return rxUnzipBytes(t, b)
}

func rxUnzipBytes(t *testing.T, data []byte) rxPack {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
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
	sc := bufio.NewScanner(bytes.NewReader(p.files["records.jsonl"]))
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("records.jsonl: %v", err)
		}
		p.lines = append(p.lines, m)
	}
	return p
}

func (p rxPack) ids() []int64 {
	out := []int64{}
	for _, l := range p.lines {
		out = append(out, int64(l["id"].(float64)))
	}
	return out
}

func (p rxPack) all() string {
	var b strings.Builder
	for name, f := range p.files {
		b.WriteString(name)
		b.WriteByte('\n')
		b.Write(f)
		b.WriteByte('\n')
	}
	return b.String()
}

func rxPath(gid int64, rest string) string {
	return "/api/groups/" + gcIDs(gid) + "/record-exports" + rest
}

type rxItemJSON struct {
	ID          int64     `json:"id"`
	SubmittedAt time.Time `json:"submitted_at"`
	SubmittedBy *struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"submitted_by"`
	Filter map[string]any `json:"filter"`
	Limit  struct {
		Mode string `json:"mode"`
		N    int    `json:"n"`
	} `json:"limit"`
	WithImages        bool       `json:"with_images"`
	Redaction         *[]string  `json:"redaction"`
	Status            string     `json:"status"`
	FailReason        *string    `json:"fail_reason"`
	CountsTowardLimit bool       `json:"counts_toward_limit"`
	Ahead             *int64     `json:"ahead"`
	Matched           int64      `json:"matched"`
	Progress          int64      `json:"progress"`
	Records           *int64     `json:"records"`
	SkippedRecords    *int64     `json:"skipped_records"`
	Images            *int64     `json:"images"`
	SkippedImages     *int64     `json:"skipped_images"`
	SizeBytes         *int64     `json:"size_bytes"`
	ExpiresAt         *time.Time `json:"expires_at"`
}

type rxListJSON struct {
	Items []rxItemJSON `json:"items"`
	Total int64        `json:"total"`
	Page  int          `json:"page"`
	Limit int          `json:"limit"`
	Quota struct {
		Limit    int       `json:"limit"`
		Period   string    `json:"period"`
		Used     int64     `json:"used"`
		ResetsAt time.Time `json:"resets_at"`
	} `json:"quota"`
	Window struct {
		Start      string     `json:"start"`
		End        string     `json:"end"`
		Timezone   string     `json:"timezone"`
		Open       bool       `json:"open"`
		NextOpenAt *time.Time `json:"next_open_at"`
	} `json:"window"`
	MaxBytes int64 `json:"max_bytes"`
}

func (e *rxEnv) rxCreate(t *testing.T, c *http.Client, gid int64, body map[string]any) gcResp {
	t.Helper()
	if _, ok := body["limit"]; !ok {
		body["limit"] = map[string]any{"mode": "all"}
	}
	return e.call(t, c, http.MethodPost, rxPath(gid, ""), body)
}

func (e *rxEnv) rxMustCreate(t *testing.T, c *http.Client, gid int64, body map[string]any) rxItemJSON {
	t.Helper()
	r := e.rxCreate(t, c, gid, body)
	r.want(t, "createRecordExport", http.StatusCreated)
	var it rxItemJSON
	mustJSON(t, r.body, &it)
	return it
}

func (e *rxEnv) rxList(t *testing.T, c *http.Client, gid int64) rxListJSON {
	t.Helper()
	r := e.call(t, c, http.MethodGet, rxPath(gid, "?limit=100"), nil)
	r.want(t, "listRecordExports", http.StatusOK)
	var l rxListJSON
	mustJSON(t, r.body, &l)
	return l
}

type rxRaw struct {
	code   int
	header http.Header
	body   []byte
}

func (e *rxEnv) rxDo(t *testing.T, c *http.Client, method, path string, header http.Header) rxRaw {
	t.Helper()
	req, err := http.NewRequest(method, e.BaseURL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	nc := *c
	nc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := nc.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return rxRaw{code: resp.StatusCode, header: resp.Header, body: b}
}

func (e *rxEnv) rxDownload(t *testing.T, c *http.Client, gid, id int64) rxRaw {
	t.Helper()
	return e.rxDo(t, c, http.MethodGet, rxPath(gid, "/"+gcIDs(id)+"/download"), nil)
}

func (e *rxEnv) rxSetTitle(t *testing.T, gid int64, title string) {
	t.Helper()
	if err := e.DB.Model(&store.Group{}).Where("id = ?", gid).Update("title", title).Error; err != nil {
		t.Fatal(err)
	}
}
