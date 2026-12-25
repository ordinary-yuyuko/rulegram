package recordexports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/exportpack"
	"github.com/madousho-ai/madoumaki/internal/exportstore"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type Options struct {
	DB       *gorm.DB
	Backends *exportstore.Registry
	Images   exportpack.Images
	Location *time.Location
	TempDir  string
	Clock    func() time.Time
	Log      *slog.Logger

	ScheduleEvery time.Duration
	CleanEvery    time.Duration
}

type Service struct {
	o     Options
	owner string
}

func New(o Options) *Service {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Location == nil {
		o.Location = time.UTC
	}
	if o.Backends == nil {
		o.Backends = exportstore.NewRegistry("", nil)
	}
	if o.ScheduleEvery == 0 {
		o.ScheduleEvery = 10 * time.Second
	}
	if o.CleanEvery == 0 {
		o.CleanEvery = 10 * time.Minute
	}
	return &Service{o: o, owner: newOwner()}
}

const (
	ReasonInvalidInput       = "invalid_input"
	ReasonExportsDisabled    = "exports_disabled"
	ReasonRateLimited        = "rate_limited"
	ReasonNothingToExport    = "nothing_to_export"
	ReasonNotQueued          = "not_queued"
	ReasonNotReady           = "not_ready"
	ReasonBackendUnavailable = "backend_unavailable"

	maxFilterLabels = 10
	maxLinkTTL      = 5 * time.Minute
)

type FieldError struct {
	Field string
	Code  string
}

type OpError struct {
	Reason   string
	Fields   []FieldError
	ResetsAt time.Time
}

func (e *OpError) Error() string {
	var b strings.Builder
	b.WriteString(e.Reason)
	for _, f := range e.Fields {
		b.WriteString(" [")
		b.WriteString(f.Field)
		b.WriteString(" ")
		b.WriteString(f.Code)
		b.WriteString("]")
	}
	return b.String()
}

var (
	ErrNotFound    = store.ErrNotFound
	ErrNotQueued   = &OpError{Reason: ReasonNotQueued}
	ErrNotReady    = &OpError{Reason: ReasonNotReady}
	ErrUnavailable = &OpError{Reason: ReasonBackendUnavailable}
)

var redactionOptions = []string{"group", "user_ids", "names", "profiles", "contacts", "links"}

var events = []string{"message", "member_join", "join_request"}

type Filter struct {
	BlueprintID int64      `json:"blueprint_id,omitempty"`
	Event       string     `json:"event,omitempty"`
	Labels      []string   `json:"labels,omitempty"`
	Since       *time.Time `json:"since,omitempty"`
	Until       *time.Time `json:"until,omitempty"`
}

func (f Filter) store() store.RecordFilter {
	rf := store.RecordFilter{Event: f.Event, Labels: f.Labels, Since: f.Since, Until: f.Until}
	if f.BlueprintID != 0 {
		rf.BlueprintID = &f.BlueprintID
	}
	return rf
}

type Limit struct {
	Mode string
	N    int
}

type Query struct {
	Filter Filter
	Limit  Limit
}

type SubmitInput struct {
	Query

	WithImages bool
	Redaction  *[]string
}

type Submitter struct {
	ID   int64
	Name string
}

type Preview struct {
	Matched    int64
	WillExport int64
}

type Export struct {
	ID                int64
	SubmittedAt       time.Time
	SubmittedBy       *Submitter
	Filter            Filter
	Limit             Limit
	WithImages        bool
	Redaction         *[]string
	Status            string
	FailReason        string
	CountsTowardLimit bool
	Ahead             *int64
	Matched           int64
	Progress          int64
	Records           *int64
	SkippedRecords    *int64
	Images            *int64
	SkippedImages     *int64
	SizeBytes         *int64
	ExpiresAt         *time.Time
}

type Quota struct {
	Limit    int
	Period   string
	Used     int64
	ResetsAt time.Time
}

type Window struct {
	Start      string
	End        string
	Timezone   string
	Open       bool
	NextOpenAt *time.Time
}

type List struct {
	Items    []Export
	Total    int64
	Page     int
	Limit    int
	Quota    Quota
	Window   Window
	MaxBytes int64
}

func (s *Service) Now() time.Time {
	return s.o.Clock()
}

func (s *Service) Timezone() string {
	return s.o.Location.String()
}

func (s *Service) Enabled() bool {
	_, _, ok := s.o.Backends.Current()
	return ok
}

func checkQuery(q Query) []FieldError {
	var fs []FieldError
	if len(q.Filter.Labels) > maxFilterLabels {
		fs = append(fs, FieldError{Field: "filter.labels", Code: "too_many"})
	}
	if q.Filter.Event != "" && !slices.Contains(events, q.Filter.Event) {
		fs = append(fs, FieldError{Field: "filter.event", Code: codeOutOfRange})
	}
	switch q.Limit.Mode {
	case exportpack.LimitAll:
		if q.Limit.N != 0 {
			fs = append(fs, FieldError{Field: "limit.n", Code: "not_applicable"})
		}
	case exportpack.LimitNewest, exportpack.LimitOldest:
		if q.Limit.N < 1 {
			fs = append(fs, FieldError{Field: "limit.n", Code: codeOutOfRange})
		}
	default:
		fs = append(fs, FieldError{Field: "limit.mode", Code: codeOutOfRange})
	}
	return fs
}

func checkSubmit(in SubmitInput) error {
	fs := checkQuery(in.Query)
	if in.Redaction != nil {
		seen := map[string]bool{}
		for _, o := range *in.Redaction {
			if !slices.Contains(redactionOptions, o) {
				fs = append(fs, FieldError{Field: "redaction", Code: codeOutOfRange})
				break
			}
			if seen[o] {
				fs = append(fs, FieldError{Field: "redaction", Code: "duplicate"})
				break
			}
			seen[o] = true
		}
	}
	if len(fs) > 0 {
		return &OpError{Reason: ReasonInvalidInput, Fields: fs}
	}
	return nil
}

func willExport(matched int64, l Limit) int64 {
	if l.Mode != exportpack.LimitAll && int64(l.N) < matched {
		return int64(l.N)
	}
	return matched
}

func (s *Service) Preview(ctx context.Context, groupID int64, in Query) (Preview, error) {
	if fs := checkQuery(in); len(fs) > 0 {
		return Preview{}, &OpError{Reason: ReasonInvalidInput, Fields: fs}
	}
	maxID, err := store.MaxRecordID(ctx, s.o.DB, groupID)
	if err != nil {
		return Preview{}, err
	}
	n, err := store.CountRecordsUpTo(ctx, s.o.DB, groupID, in.Filter.store(), maxID)
	if err != nil {
		return Preview{}, err
	}
	return Preview{Matched: n, WillExport: willExport(n, in.Limit)}, nil
}

func (s *Service) Submit(ctx context.Context, groupID int64, by Submitter, in SubmitInput, recheck func(*store.Group) error) (Export, error) {
	if err := checkSubmit(in); err != nil {
		return Export{}, err
	}
	filter, err := json.Marshal(in.Filter)
	if err != nil {
		return Export{}, err
	}
	var redaction *string
	if in.Redaction != nil {
		b, err := json.Marshal(append([]string{}, *in.Redaction...))
		if err != nil {
			return Export{}, err
		}
		r := string(b)
		redaction = &r
	}
	now := s.o.Clock().UTC()
	var row store.RecordExport
	err = s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 看起来是多余的更新，但不能去掉也不能挪后：SQLite 上 FOR UPDATE 被驱动丢掉，只有真的写一次群这一行，
		// 两个进程的提交才会排队，次数才不会超
		n, err := store.TouchGroup(ctx, tx, groupID)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		g, err := store.GetGroup(ctx, tx, groupID)
		if err != nil {
			return err
		}
		if g.BotStatus != store.BotStatusPresent {
			return ErrNotFound
		}
		if recheck != nil {
			if err := recheck(g); err != nil {
				return err
			}
		}
		if !s.Enabled() {
			return &OpError{Reason: ReasonExportsDisabled}
		}
		set, err := settingsIn(ctx, tx)
		if err != nil {
			return err
		}
		if set.LimitCount == 0 {
			return &OpError{Reason: ReasonExportsDisabled}
		}
		if set.LimitCount != Unlimited {
			start, next := periodBounds(now, set.LimitPeriod, s.o.Location)
			used, err := store.CountRecordExportsSince(ctx, tx, groupID, start)
			if err != nil {
				return err
			}
			if used >= int64(set.LimitCount) {
				return &OpError{Reason: ReasonRateLimited, ResetsAt: next}
			}
		}
		maxID, err := store.MaxRecordID(ctx, tx, groupID)
		if err != nil {
			return err
		}
		matched, err := store.CountRecordsUpTo(ctx, tx, groupID, in.Filter.store(), maxID)
		if err != nil {
			return err
		}
		if matched == 0 {
			return &OpError{Reason: ReasonNothingToExport}
		}
		row = store.RecordExport{
			GroupID: groupID, SubmittedBy: &by.ID, SubmittedByName: by.Name, SubmittedAt: now, Filter: string(filter),
			MaxRecordID: maxID, LimitMode: in.Limit.Mode, LimitN: in.Limit.N, WithImages: in.WithImages, Redaction: redaction,
			Status: store.RecordExportQueued, CountsTowardLimit: true, MatchedCount: willExport(matched, in.Limit),
		}
		return store.InsertRecordExport(ctx, tx, &row)
	})
	if err != nil {
		return Export{}, err
	}
	return s.view(ctx, row)
}

func (s *Service) view(ctx context.Context, r store.RecordExport) (Export, error) {
	e := Export{
		ID: r.ID, SubmittedAt: r.SubmittedAt, Limit: Limit{Mode: r.LimitMode, N: r.LimitN}, WithImages: r.WithImages,
		Status: r.Status, FailReason: r.FailReason, CountsTowardLimit: r.CountsTowardLimit, Matched: r.MatchedCount, Progress: r.ProgressRecords,
	}
	if r.SubmittedBy != nil {
		e.SubmittedBy = &Submitter{ID: *r.SubmittedBy, Name: r.SubmittedByName}
	}
	if err := json.Unmarshal([]byte(r.Filter), &e.Filter); err != nil {
		return Export{}, fmt.Errorf("recordexports: decode filter of export %d: %w", r.ID, err)
	}
	if r.Redaction != nil {
		var opts []string
		if err := json.Unmarshal([]byte(*r.Redaction), &opts); err != nil {
			return Export{}, fmt.Errorf("recordexports: decode redaction of export %d: %w", r.ID, err)
		}
		if opts == nil {
			opts = []string{}
		}
		e.Redaction = &opts
	}
	switch r.Status {
	case store.RecordExportQueued:
		n, err := store.CountRecordExportsAhead(ctx, s.o.DB, r.ID)
		if err != nil {
			return Export{}, err
		}
		e.Ahead = &n
	case store.RecordExportReady:
		e.Records, e.SkippedRecords, e.Images, e.SkippedImages = &r.RecordCount, &r.SkippedRecords, &r.ImageCount, &r.SkippedImages
		e.SizeBytes, e.ExpiresAt = &r.SizeBytes, r.ExpiresAt
	}
	return e, nil
}

func (s *Service) List(ctx context.Context, groupID int64, page, limit int) (List, error) {
	rows, total, err := store.ListRecordExports(ctx, s.o.DB, groupID, (page-1)*limit, limit)
	if err != nil {
		return List{}, err
	}
	l := List{Items: make([]Export, 0, len(rows)), Total: total, Page: page, Limit: limit}
	for _, r := range rows {
		e, err := s.view(ctx, r)
		if err != nil {
			return List{}, err
		}
		l.Items = append(l.Items, e)
	}
	set, err := s.Settings(ctx)
	if err != nil {
		return List{}, err
	}
	start, next := periodBounds(s.o.Clock(), set.LimitPeriod, s.o.Location)
	used, err := store.CountRecordExportsSince(ctx, s.o.DB, groupID, start)
	if err != nil {
		return List{}, err
	}
	l.Quota = Quota{Limit: set.LimitCount, Period: set.LimitPeriod, Used: used, ResetsAt: next}
	now := s.o.Clock()
	l.Window = Window{Start: set.WindowStart, End: set.WindowEnd, Timezone: s.o.Location.String(),
		Open: inWindow(now, set.WindowStart, set.WindowEnd, s.o.Location), NextOpenAt: nextOpen(now, set.WindowStart, set.WindowEnd, s.o.Location)}
	l.MaxBytes = set.MaxBytes
	return l, nil
}

func (s *Service) visible(ctx context.Context, groupID, id int64) (*store.RecordExport, error) {
	r, err := store.GetRecordExport(ctx, s.o.DB, groupID, id)
	if err != nil {
		return nil, err
	}
	if r.Purge {
		return nil, ErrNotFound
	}
	return r, nil
}

func (s *Service) Cancel(ctx context.Context, groupID, id int64) error {
	n, err := store.CancelRecordExport(ctx, s.o.DB, groupID, id, s.o.Clock())
	if err != nil || n > 0 {
		return err
	}
	if _, err := s.visible(ctx, groupID, id); err != nil {
		return err
	}
	return ErrNotQueued
}

func (s *Service) Delete(ctx context.Context, groupID, id int64) error {
	n, err := store.DeleteRecordExport(ctx, s.o.DB, groupID, id, s.o.Clock())
	if err != nil || n > 0 {
		return err
	}
	if _, err := s.visible(ctx, groupID, id); err != nil {
		return err
	}
	return ErrNotReady
}

func (s *Service) Download(ctx context.Context, groupID, id int64) (exportstore.Download, error) {
	r, err := s.visible(ctx, groupID, id)
	if err != nil {
		return exportstore.Download{}, err
	}
	now := s.o.Clock()
	if r.Status != store.RecordExportReady || r.ExpiresAt == nil || !r.ExpiresAt.After(now) {
		return exportstore.Download{}, ErrNotReady
	}
	b, ok := s.o.Backends.Get(r.BackendID)
	if !ok {
		s.o.Log.WarnContext(ctx, "record export backend not configured", "export_id", r.ID, "group_id", groupID, "backend", r.BackendID)
		return exportstore.Download{}, ErrUnavailable
	}
	name, err := s.fileName(ctx, r)
	if err != nil {
		return exportstore.Download{}, err
	}
	ttl := min(maxLinkTTL, r.ExpiresAt.Sub(now))
	d, err := b.Download(ctx, fmt.Sprintf("%s/%d.zip", r.ObjectToken, r.PublishedAttempt), exportstore.DownloadOptions{FileName: name, TTL: ttl})
	if err != nil {
		s.o.Log.WarnContext(ctx, "record export download failed", "export_id", r.ID, "group_id", groupID, "backend", r.BackendID, "err", err)
		return exportstore.Download{}, ErrUnavailable
	}
	d.Name = name
	return d, nil
}

func (s *Service) fileName(ctx context.Context, r *store.RecordExport) (string, error) {
	date := r.SubmittedAt.In(s.o.Location).Format(time.DateOnly)
	redactsGroup := false
	if r.Redaction != nil {
		var opts []string
		if err := json.Unmarshal([]byte(*r.Redaction), &opts); err != nil {
			return "", fmt.Errorf("recordexports: decode redaction of export %d: %w", r.ID, err)
		}
		redactsGroup = slices.Contains(opts, "group")
	}
	if redactsGroup {
		return "执行记录-" + date + ".zip", nil
	}
	g, err := store.GetGroup(ctx, s.o.DB, r.GroupID)
	if errors.Is(err, store.ErrNotFound) {
		return "执行记录-" + date + ".zip", nil
	}
	if err != nil {
		return "", err
	}
	title := safeFileName(g.Title)
	if title == "" {
		return "执行记录-" + date + ".zip", nil
	}
	return title + "-执行记录-" + date + ".zip", nil
}

func safeFileName(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, s)
}
