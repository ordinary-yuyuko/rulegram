package records

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const TraceVersion = 3

const (
	OutcomeEnded   = "ended"
	OutcomeFailed  = "failed"
	OutcomeExpired = "expired"

	StatusOK     = "ok"
	StatusFailed = "failed"

	StatusOverBudget  = "over_budget"
	StatusUnsupported = "unsupported"

	SourceCache   = "cache"
	SourceFetched = "fetched"
	SourceTask    = "task"
	SourceSample  = "sample"

	KeptForFailed  = "failed"
	KeptForDebug   = "debug"
	KeptForExpired = "expired"

	TriggerAuto   = "auto"
	TriggerDryRun = "dry_run"

	StopWouldStop = "would_stop"
)

const (
	ExcerptRunes    = 100
	SummaryMaxBytes = 2048
)

type Trace struct {
	V             int               `json:"v"`
	ID            string            `json:"id"`
	TaskID        string            `json:"task_id"`
	GroupID       int64             `json:"group_id"`
	BlueprintID   int64             `json:"blueprint_id"`
	BlueprintName string            `json:"blueprint_name"`
	VersionID     int64             `json:"version_id"`
	Version       int               `json:"version"`
	Event         string            `json:"event"`
	Trigger       string            `json:"trigger" enum:"auto,dry_run"`
	Edited        bool              `json:"edited"`
	EditDate      *time.Time        `json:"edit_date"`
	StartedAt     time.Time         `json:"started_at"`
	DurationMS    int64             `json:"duration_ms"`
	Outcome       string            `json:"outcome"`
	StoppedFolder bool              `json:"stopped_folder"`
	Recorded      *string           `json:"recorded"`
	Labels        []string          `json:"labels"`
	Enrichment    *Enrichment       `json:"enrichment,omitempty"`
	ImageStorage  *ImageStorage     `json:"image_storage,omitempty"`
	Error         *StepError        `json:"error,omitempty"`
	Snapshot      material.Snapshot `json:"snapshot"`
	Facts         Facts             `json:"facts"`
	Profiles      []ProfileUse      `json:"profiles"`
	Images        []ImageEntry      `json:"images,omitempty"`
	Steps         []Step            `json:"steps"`
	KeptFor       string            `json:"kept_for,omitempty"`
	QueuedMS      *int64            `json:"queued_ms,omitempty"`
	// Optional and TraceVersion stays at 3: DecodeTrace accepts only the current version, so bumping it
	// would make every stored record unreadable.
	Bot *TraceBot `json:"bot,omitempty"`
}

type TraceBot struct {
	ID        int64  `json:"id"`
	OwnerTgID *int64 `json:"owner_tg_id,omitempty"`
}

const (
	EnrichmentOn         = "on"
	EnrichmentOff        = "off"
	EnrichmentNotGranted = "not_granted"
)

type Enrichment struct {
	References      string `json:"references" enum:"on,off,not_granted"`
	PublicPages     string `json:"public_pages" enum:"on,off,not_granted"`
	Images          string `json:"images" enum:"on,off,not_granted"`
	PersonalChannel string `json:"personal_channel" enum:"on,off,not_granted"`
}

const (
	ImageStorageMetadata = "metadata"
	ImageStorageStored   = "stored"
)

type ImageStorage struct {
	Wanted     string `json:"wanted" enum:"metadata,stored"`
	Actual     string `json:"actual" enum:"metadata,stored"`
	Downgraded bool   `json:"downgraded"`
}

func (t Trace) KeptImages() map[string]bool {
	kept := map[string]bool{}
	if t.ImageStorage == nil || t.ImageStorage.Actual != ImageStorageStored {
		return kept
	}
	for _, s := range t.Steps {
		if s.Decision == nil || s.Decision.Images == nil {
			continue
		}
		for _, im := range s.Decision.Images.Sent {
			kept[im.Image] = true
		}
	}
	return kept
}

type Facts struct {
	SenderIsAdmin    *bool `json:"sender_is_admin,omitempty"`
	SenderIsBot      *bool `json:"sender_is_bot,omitempty"`
	AutomaticForward *bool `json:"automatic_forward,omitempty"`
	MemberIsBot      *bool `json:"member_is_bot,omitempty"`
	AddedByAdmin     *bool `json:"added_by_admin,omitempty"`
}

type ProfileUse struct {
	Kind      string    `json:"kind" enum:"sender,reference,public_page,personal_channel,sticker_set,custom_emoji"`
	Target    string    `json:"target"`
	Source    string    `json:"source" enum:",fetched,cache,task,sample"`
	FetchedAt time.Time `json:"fetched_at"`
	Status    string    `json:"status" enum:"ok,not_found,failed,over_budget,unsupported"`
}

type ImageEntry struct {
	ID           string  `json:"id"`
	Kind         string  `json:"kind" enum:"photo,sticker,gif_first,gif_last,thumbnail,sender_avatar,channel_avatar,channel_post"`
	Owner        string  `json:"owner" enum:"message,sender"`
	Media        *int    `json:"media,omitempty"`
	FileID       string  `json:"file_id"`
	FileUniqueID string  `json:"file_unique_id"`
	Width        *int    `json:"width"`
	Height       *int    `json:"height"`
	Bytes        *int64  `json:"bytes"`
	Key          *string `json:"key" doc:"Image key; null when the image was not fetched"`
	Status       string  `json:"status" enum:"ok,too_large,unavailable,decode_failed,over_budget,failed"`
	Stored       bool    `json:"stored" doc:"This group can view the image"`
}

const (
	ImageOwnerMessage = "message"
	ImageOwnerSender  = "sender"
)

type DecisionImages struct {
	Sent   []SentImage `json:"sent"`
	Reason string      `json:"reason" enum:",llm_upstream_disallows_images"`
}

type SentImage struct {
	Ref   string `json:"ref"`
	Image string `json:"image"`
}

type Step struct {
	NodeID     string         `json:"node_id"`
	Kind       string         `json:"kind"`
	Name       string         `json:"name"`
	StartedAt  time.Time      `json:"started_at"`
	DurationMS int64          `json:"duration_ms"`
	Status     string         `json:"status"`
	Port       *string        `json:"port"`
	Error      *StepError     `json:"error,omitempty"`
	Decision   *DecisionStep  `json:"decision,omitempty"`
	Condition  *ConditionStep `json:"condition,omitempty"`
	Action     *ActionStep    `json:"action,omitempty"`
	Labels     *StepLabels    `json:"labels,omitempty"`
	KV         *KVStep        `json:"kv,omitempty"`
	Record     *StepRecord    `json:"record,omitempty"`
	Stop       string         `json:"stop,omitempty" enum:"would_stop"`
	Held       string         `json:"held,omitempty" enum:"owner_enable"`
}

const HeldOwnerEnable = "owner_enable"

type KVStep struct {
	Op       string            `json:"op"`
	Args     map[string]string `json:"args"`
	Write    bool              `json:"write"`
	DryRun   bool              `json:"dry_run,omitempty"`
	WaitedMS int64             `json:"waited_ms"`
	Result   *KVResult         `json:"result,omitempty"`
	Error    *ExprIssue        `json:"error,omitempty"`
}

type KVResult struct {
	Exists *bool `json:"exists,omitempty"`
	Value  any   `json:"value,omitempty"`
	Number any   `json:"number,omitempty"`
	Bool   any   `json:"bool,omitempty"`
	OK     *bool `json:"ok,omitempty"`
	Full   bool  `json:"full"`
}

type StepRecord struct {
	WouldRecord  bool     `json:"would_record"`
	Labels       []string `json:"labels"`
	ImageStorage string   `json:"image_storage" enum:"metadata,stored"`
	Downgraded   bool     `json:"downgraded"`
}

type StepLabels struct {
	Added   []string `json:"added"`
	Dropped []string `json:"dropped"`
}

type ActionStep struct {
	Action      string            `json:"action" enum:"delete_message,kick,ban,mute,send_message,dm_admins,approve_join_request,decline_join_request,delete_service_message,delete_sent_message"`
	Result      string            `json:"result" enum:",ok,failed,undelivered,rate_limited,dry_run"`
	Reason      string            `json:"reason"`
	Raw         string            `json:"raw"`
	Effective   string            `json:"effective"`
	Target      *ActionTarget     `json:"target"`
	MessageID   *int              `json:"message_id"`
	Seconds     *int              `json:"seconds"`
	Text        string            `json:"text"`
	Truncated   bool              `json:"truncated"`
	Reads       []Read            `json:"reads"`
	Error       *ExprIssue        `json:"error"`
	Mentions    []ActionMention   `json:"mentions"`
	ReplyTo     *int              `json:"reply_to"`
	DeleteAfter *int              `json:"delete_after"`
	Recipients  []ActionRecipient `json:"recipients"`
	Attempts    []Attempt         `json:"attempts,omitempty"`
}

type ActionTarget struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Channel bool   `json:"channel"`
}

type ActionMention struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username,omitempty"`
	Channel  bool   `json:"channel,omitempty"`
	Source   string `json:"source,omitempty" required:"false" enum:"event,admins,fixed"`
}

type ActionRecipient struct {
	ID       int64     `json:"id"`
	Name     string    `json:"name"`
	Result   string    `json:"result" enum:"ok,failed,undelivered,rate_limited,dry_run"`
	Reason   string    `json:"reason"`
	Merged   int       `json:"merged"`
	Text     string    `json:"text,omitempty"`
	Attempts []Attempt `json:"attempts,omitempty"`
}

type ConditionStep struct {
	Expr   string     `json:"expr"`
	Result *bool      `json:"result"`
	Reads  []Read     `json:"reads"`
	Error  *ExprIssue `json:"error,omitempty"`
}

type Read struct {
	Path  string `json:"path"`
	Nil   bool   `json:"nil"`
	Value any    `json:"value,omitempty"`
	NilAt string `json:"nil_at,omitempty"`
}

type ExprIssue struct {
	Code   string `json:"code"`
	From   int    `json:"from"`
	To     int    `json:"to"`
	Param  string `json:"param"`
	Detail string `json:"detail"`
	Field  string `json:"field,omitempty"`
}

type StepError struct {
	Category string `json:"category" enum:"unavailable,upstream,timeout,internal,nil_input,expression,action,quota,group_kv,service_bot_changed"`
	Reason   string `json:"reason"`
}

type LLMUpstreamRef struct {
	Kind string `json:"kind"`
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type DecisionStep struct {
	LLMUpstream       *LLMUpstreamRef   `json:"llm_upstream"`
	Model             string            `json:"model"`
	KeyType           string            `json:"key_type"`
	Requests          int               `json:"requests"`
	InputTokens       *int64            `json:"input_tokens"`
	OutputTokens      *int64            `json:"output_tokens"`
	Material          json.RawMessage   `json:"material"`
	Response          json.RawMessage   `json:"response"`
	ResponseTruncated bool              `json:"response_truncated"`
	Answers           map[string]Answer `json:"answers"`
	Missing           []Missing         `json:"missing"`
	Images            *DecisionImages   `json:"images"`
	Attempts          []Attempt         `json:"attempts,omitempty"`
	QuotaResetAt      *time.Time        `json:"quota_reset_at,omitempty"`
}

type Attempt struct {
	StartedAt    time.Time `json:"started_at"`
	DurationMS   int64     `json:"duration_ms"`
	WaitedMS     *int64    `json:"waited_ms,omitempty"`
	Outcome      string    `json:"outcome"`
	Requests     *int      `json:"requests,omitempty"`
	RetryAfterMS *int64    `json:"retry_after_ms,omitempty"`
	Stop         string    `json:"stop,omitempty" enum:"retries_exhausted,wait_exceeds_deadline"`
}

type Answer struct {
	Yes           *bool              `json:"yes,omitempty"`
	Choice        string             `json:"choice,omitempty"`
	Uncertain     bool               `json:"uncertain,omitempty"`
	Probability   *float64           `json:"probability,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	Confidence    *float64           `json:"confidence,omitempty"`
}

type Missing struct {
	Kind   string `json:"kind"`
	Status string `json:"status"`
}

type Summary struct {
	Excerpt string          `json:"excerpt"`
	Subject *Subject        `json:"subject"`
	Answers []AnswerSummary `json:"answers"`
	Link    *string         `json:"link"`
	Failed  *FailedSummary  `json:"failed"`
}

type FailedSummary struct {
	Node     string `json:"node"`
	Category string `json:"category"`
	Reason   string `json:"reason"`
}

type Subject struct {
	Name     string  `json:"name"`
	Username *string `json:"username"`
}

type AnswerSummary struct {
	Node        string   `json:"node"`
	Question    string   `json:"question"`
	Answer      string   `json:"answer"`
	Probability *float64 `json:"probability,omitempty"`
}

func BuildSummary(t Trace, chat material.Chat) Summary {
	s := Summary{Answers: []AnswerSummary{}}
	snap := t.Snapshot
	switch {
	case snap.Message != nil:
		m := snap.Message
		switch {
		case m.Text != "":
			s.Excerpt = cutRunes(string(m.Text), ExcerptRunes)
		case m.Caption != "":
			s.Excerpt = cutRunes(string(m.Caption), ExcerptRunes)
		case len(m.Media) > 0:
			s.Excerpt = "[" + m.Media[0].Type + "]"
		}
		if p, c := snap.Sender(); c != nil {
			s.Subject = &Subject{Name: c.Title, Username: c.Username}
		} else if p != nil {
			s.Subject = &Subject{Name: p.Name, Username: p.Username}
		}
		if link := material.MessageLink(chat, m.ID); link != "" {
			s.Link = &link
		}
	case snap.Join != nil:
		s.Excerpt = cutRunes(snap.Join.Member.Name, ExcerptRunes)
		s.Subject = &Subject{Name: snap.Join.Member.Name, Username: snap.Join.Member.Username}
	case snap.JoinRequest != nil:
		a := snap.JoinRequest.Applicant
		s.Excerpt = cutRunes(a.Name, ExcerptRunes)
		s.Subject = &Subject{Name: a.Name, Username: a.Username}
	}
	for _, st := range t.Steps {
		if st.Status == StatusFailed && st.Error != nil && s.Failed == nil {
			s.Failed = &FailedSummary{Node: st.Name, Category: st.Error.Category, Reason: st.Error.Reason}
		}
		if st.Decision == nil || st.Status != StatusOK {
			continue
		}
		names := make([]string, 0, len(st.Decision.Answers))
		for q := range st.Decision.Answers {
			names = append(names, q)
		}
		slices.Sort(names)
		for _, q := range names {
			a := st.Decision.Answers[q]
			s.Answers = append(s.Answers, AnswerSummary{Node: st.Name, Question: q, Answer: llmclient.Answer{Uncertain: a.Uncertain, Yes: a.Yes != nil && *a.Yes, Choice: a.Choice}.Word(), Probability: a.Probability})
		}
	}
	fit(&s)
	return s
}

func fit(s *Summary) {
	size := func() int { b, _ := json.Marshal(s); return len(b) }
	for size() > SummaryMaxBytes && s.Excerpt != "" {
		n := utf8.RuneCountInString(s.Excerpt) / 2
		s.Excerpt = cutRunes(s.Excerpt, n)
	}
	for size() > SummaryMaxBytes && len(s.Answers) > 0 {
		s.Answers = s.Answers[:len(s.Answers)-1]
	}
}

func cutRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	i := 0
	for j := range s {
		if i == n {
			return s[:j]
		}
		i++
	}
	return s
}

type Options struct {
	DB       *gorm.DB
	KV       *kv.Store
	Clock    func() time.Time
	TraceTTL time.Duration
	TraceCap int
	Log      *slog.Logger
}

type Service struct {
	o Options
}

func New(o Options) *Service {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.TraceTTL == 0 {
		o.TraceTTL = 24 * time.Hour
	}
	if o.TraceCap == 0 {
		o.TraceCap = 50
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Service{o: o}
}

func (s *Service) WriteRecord(ctx context.Context, t Trace) error {
	sum, err := json.Marshal(BuildSummary(t, t.Snapshot.Chat))
	if err != nil {
		return fmt.Errorf("summary: %w", err)
	}
	t.KeptFor = ""
	if t.Labels == nil {
		t.Labels = []string{}
	}
	tr, err := json.Marshal(t)
	if err != nil {
		return fmt.Errorf("trace: %w", err)
	}
	r := store.ExecutionRecord{
		CreatedAt:     s.o.Clock().UTC(),
		GroupID:       t.GroupID,
		BlueprintID:   t.BlueprintID,
		BlueprintName: t.BlueprintName,
		VersionID:     t.VersionID,
		Event:         t.Event,
		Trigger:       t.Trigger,
		Edited:        t.Edited,
		TaskID:        t.TaskID,
		Summary:       string(sum),
		Trace:         string(tr),
	}
	if r.Trigger == "" {
		r.Trigger = TriggerAuto
	}
	if t.Bot != nil {
		id := t.Bot.ID
		r.BotID, r.BotOwnerTgID = &id, t.Bot.OwnerTgID
	}
	snap := t.Snapshot
	if snap.Message != nil {
		id := int64(snap.Message.ID)
		r.TgMessageID = &id
		if p, c := snap.Sender(); c != nil {
			r.SubjectTgID = &c.ID
		} else if p != nil {
			r.SubjectTgID = &p.ID
		}
	} else if snap.Join != nil {
		id := snap.Join.Member.ID
		r.SubjectTgID = &id
	} else if snap.JoinRequest != nil {
		id := snap.JoinRequest.Applicant.ID
		r.SubjectTgID = &id
	}
	return s.o.DB.Transaction(func(tx *gorm.DB) error {
		if err := store.InsertRecord(ctx, tx, &r); err != nil {
			return err
		}
		if err := store.InsertRecordLabels(ctx, tx, r.ID, r.GroupID, t.Labels); err != nil {
			return err
		}
		refs := imageRefs(t)
		for i := range refs {
			refs[i].RecordID = &r.ID
		}
		return store.InsertImageRefs(ctx, tx, refs)
	})
}

func imageRefs(t Trace) []store.ImageRef {
	var refs []store.ImageRef
	kept := t.KeptImages()
	at := map[string]int{}
	for _, it := range t.Images {
		if !it.Stored || it.Key == nil {
			continue
		}
		i, ok := at[*it.Key]
		if !ok {
			i = len(refs)
			at[*it.Key] = i
			refs = append(refs, store.ImageRef{GroupID: t.GroupID, Key: *it.Key})
		}
		refs[i].Strong = refs[i].Strong || kept[it.ID]
	}
	return refs
}

func (s *Service) ListRecords(ctx context.Context, groupID int64, f store.RecordFilter, offset, limit int) ([]store.RecordListItem, int64, error) {
	total, err := store.CountRecords(ctx, s.o.DB, groupID, f)
	if err != nil {
		return nil, 0, err
	}
	items, err := store.ListRecords(ctx, s.o.DB, groupID, f, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]int64, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	labels, err := store.RecordLabels(ctx, s.o.DB, ids)
	if err != nil {
		return nil, 0, err
	}
	for i := range items {
		items[i].Labels = labels[items[i].ID]
		if items[i].Labels == nil {
			items[i].Labels = []string{}
		}
	}
	return items, total, nil
}

func (s *Service) GetRecord(ctx context.Context, groupID, id int64) (*store.ExecutionRecord, *Trace, error) {
	r, err := store.GetRecord(ctx, s.o.DB, groupID, id)
	if err != nil {
		return nil, nil, err
	}
	t, err := DecodeTrace([]byte(r.Trace))
	if err != nil {
		return nil, nil, fmt.Errorf("record %d trace: %w", id, err)
	}
	return r, &t, nil
}
