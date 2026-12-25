package exportpack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	LimitAll    = "all"
	LimitNewest = "newest"
	LimitOldest = "oldest"
)

var pageSize = 200

type Images interface {
	Open(ctx context.Context, groupID int64, key string) (io.ReadCloser, int64, error)
}

type Deps struct {
	DB     *gorm.DB
	Images Images
	Clock  func() time.Time
}

type Input struct {
	ExportID    int64
	Attempt     int
	Group       store.Group
	Filter      store.RecordFilter
	MaxRecordID int64
	LimitMode   string
	LimitN      int
	WithImages  bool
	Redaction   *[]string
	SubmittedAt time.Time
	MaxBytes    int64
	TempDir     string
}

type Progress struct{ Records int }

type Artifact struct {
	Path           string
	Size           int64
	Records        int
	SkippedRecords int
	Images         int
	SkippedImages  int
}

type manifestGroup struct {
	ID       int64   `json:"id"`
	Title    string  `json:"title"`
	Username *string `json:"username"`
}

type manifestFilter struct {
	BlueprintID *int64   `json:"blueprint_id,omitempty"`
	Event       string   `json:"event,omitempty"`
	Labels      []string `json:"labels,omitempty"`
	Since       *string  `json:"since,omitempty"`
	Until       *string  `json:"until,omitempty"`
}

type manifestLimit struct {
	Mode string `json:"mode"`
	N    int    `json:"n"`
}

type manifest struct {
	Format             string         `json:"format"`
	FormatVersion      int            `json:"format_version"`
	Group              manifestGroup  `json:"group"`
	Filter             manifestFilter `json:"filter"`
	Limit              manifestLimit  `json:"limit"`
	WithImages         bool           `json:"with_images"`
	Redaction          *[]string      `json:"redaction"`
	IDsAreDatasetLocal bool           `json:"ids_are_dataset_local"`
	SubmittedAt        string         `json:"submitted_at"`
	PackedAt           string         `json:"packed_at"`
	Records            int            `json:"records"`
	SkippedRecords     int            `json:"skipped_records"`
	Images             int            `json:"images"`
	SkippedImages      int            `json:"skipped_images"`
}

type builder struct {
	d     Deps
	in    Input
	pw    *packWriter
	liner *liner
	art   Artifact
	paths map[string]string
	gone  map[string]bool
}

func Build(ctx context.Context, d Deps, in Input, progress func(Progress)) (*Artifact, error) {
	start := d.Clock().UTC()
	name, err := currentGroupUsername(ctx, d.DB, in.Group.ID)
	if err != nil {
		return nil, err
	}
	var username *string
	if name != "" {
		username = &name
	}
	after := int64(0)
	if in.LimitMode == LimitNewest {
		id, ok, err := store.NthNewestMatching(ctx, d.DB, in.Group.ID, in.Filter, in.MaxRecordID, in.LimitN)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrEmpty
		}
		after = id - 1
	}
	pw, err := newPackWriter(in.TempDir, TempBase(in.ExportID, in.Attempt), start)
	if err != nil {
		return nil, err
	}
	b := &builder{d: d, in: in, pw: pw, liner: newLiner(d.DB), paths: map[string]string{}, gone: map[string]bool{}}
	b.liner.redaction = in.Redaction
	b.liner.group = groupInfo{ChatID: in.Group.ChatID, Title: in.Group.Title, Username: username}
	art, err := b.run(ctx, after, start, username, progress)
	if err != nil {
		pw.remove()
		return nil, err
	}
	return art, nil
}

func currentGroupUsername(ctx context.Context, db *gorm.DB, groupID int64) (string, error) {
	id, err := store.MaxRecordID(ctx, db, groupID)
	if err != nil || id == 0 {
		return "", err
	}
	r, err := store.GetRecord(ctx, db, groupID, id)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if t, derr := records.DecodeTrace([]byte(r.Trace)); derr == nil && t.Snapshot.Chat.Username != nil {
		return *t.Snapshot.Chat.Username, nil
	}
	return "", nil
}

func (b *builder) run(ctx context.Context, after int64, start time.Time, username *string, progress func(Progress)) (*Artifact, error) {
	in := b.in
	read := 0
	for {
		page, err := store.RecordExportPage(ctx, b.d.DB, in.Group.ID, in.Filter, after, in.MaxRecordID, pageSize)
		if err != nil {
			return nil, err
		}
		if len(page) == 0 {
			break
		}
		full := false
		for _, rec := range page {
			after = rec.ID
			read++
			if err := b.record(ctx, rec.ExecutionRecord); err != nil {
				return nil, err
			}
			if in.LimitMode != LimitAll && b.art.Records >= in.LimitN {
				full = true
				break
			}
		}
		if err := b.pw.flush(); err != nil {
			return nil, err
		}
		if progress != nil {
			progress(Progress{Records: b.art.Records})
		}
		if b.pw.Written() > in.MaxBytes {
			return nil, ErrTooLarge
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if full || len(page) < pageSize {
			break
		}
	}
	if b.art.Records == 0 {
		if read > 0 {
			return nil, ErrUnreadable
		}
		return nil, ErrEmpty
	}
	m := b.manifest(start, username)
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	path, err := b.pw.finish(raw)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(path)
	if err != nil {
		os.Remove(path)
		return nil, err
	}
	if fi.Size() > in.MaxBytes {
		os.Remove(path)
		return nil, ErrTooLarge
	}
	b.art.Path, b.art.Size = path, fi.Size()
	return &b.art, nil
}

func (b *builder) record(ctx context.Context, rec store.ExecutionRecord) error {
	t, err := records.DecodeTrace([]byte(rec.Trace))
	if err != nil {
		b.art.SkippedRecords++
		return nil //nolint:nilerr // an undecodable trace is counted as skipped, not fatal to the export
	}
	ln, err := b.liner.line(ctx, rec, t)
	if err != nil {
		return err
	}
	if b.in.WithImages {
		if err := b.images(ctx, t, ln); err != nil {
			return err
		}
	}
	line, err := json.Marshal(ln)
	if err != nil {
		return err
	}
	if err := b.pw.writeLine(append(line, '\n')); err != nil {
		return err
	}
	b.art.Records++
	return nil
}

func (b *builder) images(ctx context.Context, t records.Trace, ln *Line) error {
	keys := map[string]*string{}
	for _, im := range t.Images {
		if im.Status == records.StatusOK && im.Key != nil && *im.Key != "" {
			keys[im.ID] = im.Key
		}
	}
	seen := map[string]bool{}
	for i := range ln.Trace.Images {
		e := &ln.Trace.Images[i]
		k := keys[e.ID]
		if k == nil {
			continue
		}
		path, err := b.image(ctx, *k)
		if err != nil {
			return err
		}
		if path == "" {
			continue
		}
		e.File = &path
		if !seen[path] {
			seen[path] = true
			ln.Images = append(ln.Images, path)
		}
	}
	return nil
}

func (b *builder) image(ctx context.Context, key string) (string, error) {
	if p, ok := b.paths[key]; ok {
		return p, nil
	}
	if b.gone[key] {
		return "", nil
	}
	rc, _, err := b.d.Images.Open(ctx, b.in.Group.ID, key)
	if errors.Is(err, store.ErrNotFound) {
		b.gone[key] = true
		b.art.SkippedImages++
		return "", nil
	}
	if err != nil {
		return "", err
	}
	// 先把整张图读进内存再开 zip 条目，不要改成边读边写：条目一开就撤不回，
	// 读到一半出错会在包里留一张残缺的图。
	room := b.in.MaxBytes - b.pw.Written()
	data, err := io.ReadAll(io.LimitReader(rc, room+1))
	rc.Close()
	if err != nil {
		return "", err
	}
	if int64(len(data)) > room {
		return "", ErrTooLarge
	}
	name := "images/" + key + ".png"
	if b.in.Redaction != nil {
		name = fmt.Sprintf("images/%06d.png", len(b.paths)+1)
	}
	if err := b.pw.writeImage(name, data); err != nil {
		return "", err
	}
	b.paths[key] = name
	b.art.Images++
	return name, nil
}

func (b *builder) manifest(start time.Time, username *string) manifest {
	in := b.in
	m := manifest{
		Format: "madoumaki.record-export", FormatVersion: 1,
		Group:       manifestGroup{ID: in.Group.ID, Title: in.Group.Title, Username: username},
		Filter:      manifestFilter{BlueprintID: in.Filter.BlueprintID, Event: in.Filter.Event, Labels: in.Filter.Labels},
		Limit:       manifestLimit{Mode: in.LimitMode, N: in.LimitN},
		WithImages:  in.WithImages,
		Redaction:   in.Redaction,
		SubmittedAt: in.SubmittedAt.UTC().Format(time.RFC3339),
		PackedAt:    start.Format(time.RFC3339),
		Records:     b.art.Records, SkippedRecords: b.art.SkippedRecords, Images: b.art.Images, SkippedImages: b.art.SkippedImages,
	}
	if in.LimitMode == LimitAll {
		m.Limit.N = 0
	}
	if in.Filter.Since != nil {
		s := in.Filter.Since.UTC().Format(time.RFC3339)
		m.Filter.Since = &s
	}
	if in.Filter.Until != nil {
		s := in.Filter.Until.UTC().Format(time.RFC3339)
		m.Filter.Until = &s
	}
	if r := in.Redaction; r != nil {
		for _, o := range *r {
			if o == optGroup {
				m.Group = manifestGroup{ID: 1, Title: "group_1"}
			}
			if o == optGroup || o == optUserIDs {
				m.IDsAreDatasetLocal = true
			}
		}
	}
	return m
}
