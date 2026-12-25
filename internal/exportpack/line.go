package exportpack

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/store"
)

// 导出用的结构单独定义，从执行链逐个字段拷，不要改成「把执行链序列化再删几个键」：
// 那样执行链以后加的字段会默认漏进包里。新字段要先登记进 fields.go，再在这里决定怎么拷。
type Line struct {
	ID        int64         `json:"id"`
	CreatedAt time.Time     `json:"created_at"`
	Event     string        `json:"event"`
	Edited    bool          `json:"edited"`
	Blueprint lineBlueprint `json:"blueprint"`
	Labels    []string      `json:"labels"`
	Images    []string      `json:"images"`
	Trace     outTrace      `json:"trace"`
}

type lineBlueprint struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Version int    `json:"version"`
}

type present[T any] struct {
	V   *T
	Set bool
}

func some[T any](v T) present[T] { return present[T]{V: &v, Set: true} }

func (p present[T]) IsZero() bool { return !p.Set }

func (p present[T]) MarshalJSON() ([]byte, error) { return json.Marshal(p.V) }

func (p *present[T]) UnmarshalJSON(b []byte) error {
	p.Set = true
	p.V = nil
	if string(b) == "null" {
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	p.V = &v
	return nil
}

type outTrace struct {
	ID            string           `json:"id"`
	TaskID        string           `json:"task_id"`
	GroupID       int64            `json:"group_id"`
	BlueprintID   int64            `json:"blueprint_id"`
	BlueprintName string           `json:"blueprint_name"`
	VersionID     int64            `json:"version_id"`
	Version       int              `json:"version"`
	Event         string           `json:"event"`
	Trigger       string           `json:"trigger"`
	Edited        bool             `json:"edited"`
	EditDate      *time.Time       `json:"edit_date"`
	StartedAt     time.Time        `json:"started_at"`
	DurationMS    int64            `json:"duration_ms"`
	Outcome       string           `json:"outcome"`
	StoppedFolder bool             `json:"stopped_folder"`
	Recorded      *string          `json:"recorded"`
	Labels        []string         `json:"labels"`
	Enrichment    *outEnrichment   `json:"enrichment,omitempty"`
	ImageStorage  *outImageStorage `json:"image_storage,omitempty"`
	Error         *outStepError    `json:"error,omitempty"`
	Snapshot      outSnapshot      `json:"snapshot"`
	Facts         outFacts         `json:"facts"`
	Profiles      []outProfileUse  `json:"profiles"`
	Images        []outImageEntry  `json:"images,omitempty"`
	Steps         []any            `json:"steps"`
	QueuedMS      *int64           `json:"queued_ms,omitempty"`
	Bot           *outTraceBot     `json:"bot,omitempty"`
}

type outTraceBot struct {
	ID        int64  `json:"id"`
	OwnerTgID *int64 `json:"owner_tg_id,omitempty"`
}

type outEnrichment struct {
	References      string `json:"references"`
	PublicPages     string `json:"public_pages"`
	Images          string `json:"images"`
	PersonalChannel string `json:"personal_channel"`
}

type outImageStorage struct {
	Wanted     string `json:"wanted"`
	Actual     string `json:"actual"`
	Downgraded bool   `json:"downgraded"`
}

type outFacts struct {
	SenderIsAdmin    *bool `json:"sender_is_admin,omitempty"`
	SenderIsBot      *bool `json:"sender_is_bot,omitempty"`
	AutomaticForward *bool `json:"automatic_forward,omitempty"`
	MemberIsBot      *bool `json:"member_is_bot,omitempty"`
	AddedByAdmin     *bool `json:"added_by_admin,omitempty"`
}

type outProfileUse struct {
	Kind      string    `json:"kind"`
	Target    string    `json:"target"`
	Source    string    `json:"source"`
	FetchedAt time.Time `json:"fetched_at"`
	Status    string    `json:"status"`
}

type outImageEntry struct {
	ID           string          `json:"id"`
	Kind         string          `json:"kind"`
	Owner        string          `json:"owner"`
	Media        *int            `json:"media,omitempty"`
	FileID       present[string] `json:"file_id,omitzero"`
	FileUniqueID present[string] `json:"file_unique_id,omitzero"`
	Width        *int            `json:"width"`
	Height       *int            `json:"height"`
	Bytes        *int64          `json:"bytes"`
	Key          present[string] `json:"key,omitzero"`
	Status       string          `json:"status"`
	File         *string         `json:"file"`
}

type outStepError struct {
	Category string `json:"category"`
	Reason   string `json:"reason"`
}

type outSnapshot struct {
	V           int             `json:"v"`
	Event       string          `json:"event"`
	Chat        outChat         `json:"chat"`
	Message     *outMessage     `json:"message,omitempty"`
	Join        *outJoin        `json:"join,omitempty"`
	JoinRequest *outJoinRequest `json:"join_request,omitempty"`
}

type outChat struct {
	ID       int64   `json:"id"`
	Type     string  `json:"type"`
	Title    string  `json:"title,omitempty"`
	Username *string `json:"username,omitempty"`
}

type outPerson struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	Username  *string `json:"username"`
	IsBot     bool    `json:"is_bot"`
	IsPremium bool    `json:"is_premium"`
}

type outMessage struct {
	ID                 int                `json:"id"`
	Date               int                `json:"date"`
	EditDate           int                `json:"edit_date"`
	From               *outPerson         `json:"from"`
	SenderChat         *outChat           `json:"sender_chat"`
	IsAutomaticForward bool               `json:"is_automatic_forward"`
	Text               material.OptString `json:"text"`
	Entities           []outEntity        `json:"entities"`
	Caption            material.OptString `json:"caption"`
	CaptionEntities    []outEntity        `json:"caption_entities"`
	Media              []outMedia         `json:"media"`
	Buttons            [][]outButton      `json:"buttons"`
	ForwardOrigin      *outOrigin         `json:"forward_origin"`
	ViaBot             *outPerson         `json:"via_bot"`
	Quote              *string            `json:"quote"`
	Reply              *outMessage        `json:"reply"`
}

type outEntity struct {
	Type          string     `json:"type"`
	Offset        int        `json:"offset"`
	Length        int        `json:"length"`
	URL           string     `json:"url,omitempty"`
	User          *outPerson `json:"user,omitempty"`
	CustomEmojiID string     `json:"custom_emoji_id,omitempty"`
}

type outMedia struct {
	Type      string    `json:"type"`
	FileName  string    `json:"file_name,omitempty"`
	Title     string    `json:"title,omitempty"`
	Performer string    `json:"performer,omitempty"`
	MimeType  string    `json:"mime_type,omitempty"`
	Emoji     string    `json:"emoji,omitempty"`
	SetName   string    `json:"set_name,omitempty"`
	Duration  int       `json:"duration,omitempty"`
	Question  string    `json:"question,omitempty"`
	Format    string    `json:"format,omitempty"`
	Files     []outFile `json:"files,omitempty"`
}

type outFile struct {
	Role         string          `json:"role"`
	FileID       present[string] `json:"file_id,omitzero"`
	FileUniqueID present[string] `json:"file_unique_id,omitzero"`
	Width        int             `json:"width"`
	Height       int             `json:"height"`
	Bytes        int64           `json:"bytes"`
}

type outButton struct {
	Text string  `json:"text"`
	URL  *string `json:"url"`
}

type outOrigin struct {
	Type     string  `json:"type"`
	Name     string  `json:"name"`
	Username *string `json:"username,omitempty"`
}

type outJoin struct {
	Date                    int            `json:"date"`
	Member                  outPerson      `json:"member"`
	Actor                   outPerson      `json:"actor"`
	InviteLink              *outInviteLink `json:"invite_link"`
	ViaJoinRequest          bool           `json:"via_join_request"`
	ViaChatFolderInviteLink bool           `json:"via_chat_folder_invite_link"`
}

type outJoinRequest struct {
	Date       int            `json:"date"`
	Applicant  outPerson      `json:"applicant"`
	Bio        string         `json:"bio"`
	InviteLink *outInviteLink `json:"invite_link"`
}

type outInviteLink struct {
	Name    string    `json:"name,omitempty"`
	Creator outPerson `json:"creator"`
}

type outUnknownStep struct {
	NodeID string `json:"node_id"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

type outStep struct {
	NodeID     string         `json:"node_id"`
	Kind       string         `json:"kind"`
	Name       string         `json:"name"`
	StartedAt  time.Time      `json:"started_at"`
	DurationMS int64          `json:"duration_ms"`
	Status     string         `json:"status"`
	Port       *string        `json:"port"`
	Error      *outStepError  `json:"error,omitempty"`
	Decision   *outDecision   `json:"decision,omitempty"`
	Condition  *outCondition  `json:"condition,omitempty"`
	Action     *outAction     `json:"action,omitempty"`
	Labels     *outStepLabels `json:"labels,omitempty"`
	Record     *outStepRecord `json:"record,omitempty"`
	KV         *outKV         `json:"kv,omitempty"`
	Stop       string         `json:"stop,omitempty"`
	Held       string         `json:"held,omitempty"`
}

type outKV struct {
	Op       string            `json:"op"`
	Args     map[string]string `json:"args"`
	Write    bool              `json:"write"`
	DryRun   bool              `json:"dry_run,omitempty"`
	WaitedMS int64             `json:"waited_ms"`
	Result   *outKVResult      `json:"result,omitempty"`
	Error    *outExprIssue     `json:"error,omitempty"`
}

type outKVResult struct {
	Exists *bool `json:"exists,omitempty"`
	Value  any   `json:"value,omitempty"`
	OK     *bool `json:"ok,omitempty"`
	Full   bool  `json:"full"`
}

type outDecision struct {
	Requests  int                  `json:"requests"`
	Material  *outMaterial         `json:"material"`
	Answers   map[string]outAnswer `json:"answers"`
	Missing   []outMissing         `json:"missing"`
	Images    *outDecisionImages   `json:"images"`
	Attempts  []outAttempt         `json:"attempts,omitempty"`
	Questions []outQuestion        `json:"questions"`
}

type outAnswer struct {
	Yes           *bool              `json:"yes,omitempty"`
	Choice        string             `json:"choice,omitempty"`
	Uncertain     bool               `json:"uncertain,omitempty"`
	Probability   *float64           `json:"probability,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	Confidence    *float64           `json:"confidence,omitempty"`
}

type outMissing struct {
	Kind   string `json:"kind"`
	Status string `json:"status"`
}

type outDecisionImages struct {
	Sent   []outSentImage `json:"sent"`
	Reason string         `json:"reason"`
}

type outSentImage struct {
	Ref   string `json:"ref"`
	Image string `json:"image"`
}

type outAttempt struct {
	StartedAt    time.Time `json:"started_at"`
	DurationMS   int64     `json:"duration_ms"`
	WaitedMS     *int64    `json:"waited_ms,omitempty"`
	Outcome      string    `json:"outcome"`
	Requests     *int      `json:"requests,omitempty"`
	RetryAfterMS *int64    `json:"retry_after_ms,omitempty"`
	Stop         string    `json:"stop,omitempty"`
}

type outCondition struct {
	Expr   string        `json:"expr"`
	Result *bool         `json:"result"`
	Reads  []outRead     `json:"reads"`
	Error  *outExprIssue `json:"error,omitempty"`
}

type outRead struct {
	Path  string `json:"path"`
	Nil   bool   `json:"nil"`
	Value any    `json:"value,omitempty"`
	NilAt string `json:"nil_at,omitempty"`
}

type outExprIssue struct {
	Code  string `json:"code"`
	From  int    `json:"from"`
	To    int    `json:"to"`
	Param string `json:"param"`
	Field string `json:"field,omitempty"`
}

type outAction struct {
	Action      string        `json:"action"`
	Result      string        `json:"result"`
	Reason      string        `json:"reason"`
	Effective   string        `json:"effective"`
	Target      *outTarget    `json:"target"`
	MessageID   *int          `json:"message_id"`
	Seconds     *int          `json:"seconds"`
	Text        string        `json:"text"`
	Truncated   bool          `json:"truncated"`
	Reads       []outRead     `json:"reads"`
	Error       *outExprIssue `json:"error"`
	Mentions    []outMention  `json:"mentions"`
	ReplyTo     *int          `json:"reply_to"`
	DeleteAfter *int          `json:"delete_after"`
	Attempts    []outAttempt  `json:"attempts,omitempty"`
}

type outTarget struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Channel bool   `json:"channel"`
}

type outMention struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username,omitempty"`
	Channel  bool   `json:"channel,omitempty"`
}

type outStepLabels struct {
	Added   []string `json:"added"`
	Dropped []string `json:"dropped"`
}

type outStepRecord struct {
	WouldRecord  bool     `json:"would_record"`
	Labels       []string `json:"labels"`
	ImageStorage string   `json:"image_storage"`
	Downgraded   bool     `json:"downgraded"`
}

type groupInfo struct {
	ChatID   int64
	Title    string
	Username *string
}

type liner struct {
	graphs    *graphCache
	ids       *idTable
	redaction *[]string
	group     groupInfo
}

func newLiner(db *gorm.DB) *liner {
	return newLinerWith(func(ctx context.Context, groupID, id int64) (*store.BlueprintVersion, error) {
		return store.GetVersionByID(ctx, db, groupID, id)
	})
}

func newLinerWith(get versionGetter) *liner {
	return &liner{graphs: newGraphCache(get), ids: newIDTable()}
}

func (l *liner) line(ctx context.Context, rec store.ExecutionRecord, t records.Trace) (*Line, error) {
	g, err := l.graphs.graph(ctx, rec.GroupID, rec.VersionID)
	if err != nil {
		return nil, err
	}
	r := l.newRow(t, g)
	labels := r.texts(t.Labels)
	if labels == nil {
		labels = []string{}
	}
	out := &Line{
		ID:        rec.ID,
		CreatedAt: rec.CreatedAt.UTC(),
		Event:     rec.Event,
		Edited:    rec.Edited,
		Blueprint: lineBlueprint{ID: rec.BlueprintID, Name: r.text(t.BlueprintName), Version: t.Version},
		Labels:    labels,
		Images:    []string{},
		Trace:     r.trace(t),
	}
	out.Trace.Labels = labels
	if l.ids.err != nil {
		return nil, l.ids.err
	}
	return out, nil
}

func reasonCode(s string) string {
	if len(s) > 64 {
		return "other"
	}
	for _, c := range []byte(s) {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '.' || c == '-') {
			return "other"
		}
	}
	return s
}

type row struct {
	graph    *blueprint.Graph
	snap     material.Snapshot
	chat     material.Chat
	group    groupInfo
	ids      *idTable
	opts     map[string]bool
	redacted bool
	rep      replacer
	people   map[string]ident
	dropped  map[string]bool
}

func (l *liner) newRow(t records.Trace, g *blueprint.Graph) *row {
	r := &row{graph: g, snap: t.Snapshot, chat: t.Snapshot.Chat, group: l.group, ids: l.ids, opts: map[string]bool{},
		people: map[string]ident{}, dropped: map[string]bool{}}
	if l.redaction != nil {
		r.redacted = true
		for _, o := range *l.redaction {
			r.opts[o] = true
		}
	}
	r.buildReplacer()
	return r
}

func (r *row) on(opt string) bool { return r.opts[opt] }

func (r *row) isGroupChat(id int64) bool {
	return id != 0 && (id == r.chat.ID || id == r.group.ChatID)
}

func (r *row) num(p ident) int { return r.ids.person(p) }

func prefix(p ident) string {
	if p.channel {
		return "channel_"
	}
	return "user_"
}

func (r *row) alias(p ident) string { return prefix(p) + strconv.Itoa(r.num(p)) }

func (r *row) idOf(p ident) int64 {
	if !r.on(optUserIDs) {
		return p.id
	}
	return int64(r.num(p))
}

func (r *row) nameOf(p ident, s string) string {
	if !r.on(optNames) {
		return s
	}
	return r.alias(p)
}

func (r *row) usernameOf(p ident, u *string) *string {
	if u == nil || !r.on(optNames) {
		return u
	}
	v := r.alias(p)
	return &v
}

func personIdent(p material.Person) ident {
	return ident{id: p.ID, hasID: true, username: deref(p.Username), name: p.Name}
}

func chatIdent(c material.Chat) ident {
	return ident{id: c.ID, hasID: true, username: deref(c.Username), name: c.Title, channel: true}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (r *row) text(s string) string {
	out, _ := r.rep.apply(s, nil)
	return out
}

func (r *row) optText(s material.OptString) material.OptString {
	return material.OptString(r.text(string(s)))
}

func (r *row) textPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := r.text(*s)
	return &v
}

func (r *row) texts(ss []string) []string {
	if ss == nil {
		return nil
	}
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = r.text(s)
	}
	return out
}

func (r *row) replace(text string, ents []material.Entity) (string, []material.Entity) {
	return r.rep.apply(text, ents)
}

func (r *row) groupID(id int64) int64 {
	if r.on(optGroup) {
		return 1
	}
	return id
}

func (r *row) groupName(s string) string {
	if r.on(optGroup) && s != "" {
		return "group_1"
	}
	return s
}

func (r *row) groupUsername(u *string) *string {
	if r.on(optGroup) && u != nil {
		v := "group_1"
		return &v
	}
	return u
}

func (r *row) messageID(id int) int {
	if r.on(optGroup) {
		return r.ids.message(int64(id))
	}
	return id
}

func (r *row) messageIDPtr(id *int) *int {
	if id == nil {
		return nil
	}
	v := r.messageID(*id)
	return &v
}

func (r *row) link(s string) string {
	if s == "" || !r.on(optLinks) {
		return s
	}
	return "https://link.invalid/" + strconv.Itoa(r.ids.link(s))
}

func (r *row) linkPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := r.link(*s)
	return &v
}

func (r *row) snapInvite() *material.InviteLink {
	switch {
	case r.snap.Join != nil:
		return r.snap.Join.InviteLink
	case r.snap.JoinRequest != nil:
		return r.snap.JoinRequest.InviteLink
	}
	return nil
}

func (r *row) inviteLinkName(name string, creator int64) string {
	if name == "" || !r.on(optGroup) {
		return name
	}
	return "invite_link_" + strconv.Itoa(r.ids.invite(name, creator))
}

func (r *row) snapInviteName(name string) string {
	if l := r.snapInvite(); l != nil && l.Name == name {
		return r.inviteLinkName(name, l.Creator.ID)
	}
	if r.on(optGroup) && name != "" {
		return r.inviteLinkName(name, 0)
	}
	return name
}

func (r *row) inviteCreator(p material.Person) outPerson {
	if !r.on(optGroup) {
		return outPerson{ID: p.ID, Name: p.Name, Username: p.Username, IsBot: p.IsBot, IsPremium: p.IsPremium}
	}
	id := personIdent(p)
	alias := r.alias(id)
	out := outPerson{ID: int64(r.num(id)), Name: alias, IsBot: p.IsBot, IsPremium: p.IsPremium}
	if p.Username != nil {
		out.Username = &alias
	}
	return out
}

func (r *row) bio(s string) string {
	if r.on(optProfiles) {
		return ""
	}
	return r.text(s)
}

func (r *row) fileRef(s string) present[string] {
	if r.redacted {
		return present[string]{}
	}
	return some(s)
}

func (r *row) imageKey(k *string) present[string] {
	if r.redacted {
		return present[string]{}
	}
	return present[string]{V: k, Set: true}
}

func (r *row) trace(t records.Trace) outTrace {
	out := outTrace{
		ID:            t.ID,
		TaskID:        t.TaskID,
		GroupID:       r.groupID(t.GroupID),
		BlueprintID:   t.BlueprintID,
		BlueprintName: r.text(t.BlueprintName),
		VersionID:     t.VersionID,
		Version:       t.Version,
		Event:         t.Event,
		Trigger:       t.Trigger,
		Edited:        t.Edited,
		EditDate:      t.EditDate,
		StartedAt:     t.StartedAt,
		DurationMS:    t.DurationMS,
		Outcome:       t.Outcome,
		StoppedFolder: t.StoppedFolder,
		Recorded:      t.Recorded,
		Error:         stepError(t.Error),
		Snapshot:      r.snapshot(t.Snapshot),
		Facts: outFacts{SenderIsAdmin: t.Facts.SenderIsAdmin, SenderIsBot: t.Facts.SenderIsBot, AutomaticForward: t.Facts.AutomaticForward,
			MemberIsBot: t.Facts.MemberIsBot, AddedByAdmin: t.Facts.AddedByAdmin},
		QueuedMS: t.QueuedMS,
		Steps:    []any{},
	}
	if b := t.Bot; b != nil {
		out.Bot = &outTraceBot{ID: b.ID}
		if !r.on(optUserIDs) {
			out.Bot.OwnerTgID = b.OwnerTgID
		}
	}
	if e := t.Enrichment; e != nil {
		out.Enrichment = &outEnrichment{References: e.References, PublicPages: e.PublicPages, Images: e.Images, PersonalChannel: e.PersonalChannel}
	}
	if s := t.ImageStorage; s != nil {
		out.ImageStorage = &outImageStorage{Wanted: s.Wanted, Actual: s.Actual, Downgraded: s.Downgraded}
	}
	if r.on(optProfiles) {
		out.Profiles = []outProfileUse{}
	} else if t.Profiles != nil {
		out.Profiles = make([]outProfileUse, len(t.Profiles))
		for i, p := range t.Profiles {
			out.Profiles[i] = outProfileUse{Kind: p.Kind, Target: r.profileTarget(p.Target), Source: p.Source, FetchedAt: p.FetchedAt, Status: p.Status}
		}
	}
	for _, im := range t.Images {
		if r.on(optProfiles) && profileImageKinds[im.Kind] {
			r.dropped[im.ID] = true
			continue
		}
		out.Images = append(out.Images, outImageEntry{
			ID: im.ID, Kind: im.Kind, Owner: im.Owner, Media: im.Media,
			FileID: r.fileRef(im.FileID), FileUniqueID: r.fileRef(im.FileUniqueID),
			Width: im.Width, Height: im.Height, Bytes: im.Bytes, Key: r.imageKey(im.Key), Status: im.Status,
		})
	}
	for _, s := range t.Steps {
		out.Steps = append(out.Steps, r.step(s))
	}
	return out
}

func (r *row) profileTarget(s string) string {
	if id, err := strconv.ParseInt(s, 10, 64); err == nil {
		return strconv.FormatInt(r.idOf(ident{id: id, hasID: true}), 10)
	}
	return r.text(s)
}

func stepError(e *records.StepError) *outStepError {
	if e == nil {
		return nil
	}
	return &outStepError{Category: e.Category, Reason: reasonCode(e.Reason)}
}

func (r *row) snapshot(s material.Snapshot) outSnapshot {
	out := outSnapshot{V: s.V, Event: s.Event,
		Chat: outChat{ID: r.groupID(s.Chat.ID), Type: s.Chat.Type, Title: r.groupName(s.Chat.Title), Username: r.groupUsername(s.Chat.Username)}}
	if s.Message != nil {
		out.Message = r.message(s.Message)
	}
	if j := s.Join; j != nil {
		out.Join = &outJoin{Date: j.Date, Member: r.person(j.Member), Actor: r.person(j.Actor), InviteLink: r.inviteLink(j.InviteLink),
			ViaJoinRequest: j.ViaJoinRequest, ViaChatFolderInviteLink: j.ViaChatFolderInviteLink}
	}
	if j := s.JoinRequest; j != nil {
		out.JoinRequest = &outJoinRequest{Date: j.Date, Applicant: r.person(j.Applicant), Bio: r.bio(j.Bio), InviteLink: r.inviteLink(j.InviteLink)}
	}
	return out
}

func (r *row) person(p material.Person) outPerson {
	id := personIdent(p)
	return outPerson{ID: r.idOf(id), Name: r.nameOf(id, p.Name), Username: r.usernameOf(id, p.Username), IsBot: p.IsBot, IsPremium: p.IsPremium}
}

func (r *row) personPtr(p *material.Person) *outPerson {
	if p == nil {
		return nil
	}
	v := r.person(*p)
	return &v
}

func (r *row) senderChat(c *material.Chat) *outChat {
	if c == nil {
		return nil
	}
	if c.ID == r.chat.ID {
		return &outChat{ID: r.groupID(c.ID), Type: c.Type, Title: r.groupName(c.Title), Username: r.groupUsername(c.Username)}
	}
	id := chatIdent(*c)
	out := &outChat{ID: r.idOf(id), Type: c.Type, Title: c.Title, Username: r.usernameOf(id, c.Username)}
	if c.Title != "" {
		out.Title = r.nameOf(id, c.Title)
	}
	return out
}

func (r *row) inviteLink(l *material.InviteLink) *outInviteLink {
	if l == nil {
		return nil
	}
	return &outInviteLink{Name: r.inviteLinkName(l.Name, l.Creator.ID), Creator: r.inviteCreator(l.Creator)}
}

func (r *row) message(m *material.Message) *outMessage {
	out := &outMessage{
		ID: r.messageID(m.ID), Date: m.Date, EditDate: m.EditDate,
		From: r.personPtr(m.From), SenderChat: r.senderChat(m.SenderChat), IsAutomaticForward: m.IsAutomaticForward,
		ViaBot: r.personPtr(m.ViaBot), Quote: r.textPtr(m.Quote),
	}
	text, ents := r.replace(string(m.Text), m.Entities)
	out.Text, out.Entities = material.OptString(text), r.entities(ents)
	caption, cents := r.replace(string(m.Caption), m.CaptionEntities)
	out.Caption, out.CaptionEntities = material.OptString(caption), r.entities(cents)
	if m.Media != nil {
		out.Media = make([]outMedia, len(m.Media))
		for i, md := range m.Media {
			o := outMedia{Type: md.Type, FileName: r.text(md.FileName), Title: r.text(md.Title), Performer: r.text(md.Performer),
				MimeType: md.MimeType, Emoji: md.Emoji, SetName: r.text(md.SetName), Duration: md.Duration, Question: r.text(md.Question), Format: md.Format}
			for _, f := range md.Files {
				o.Files = append(o.Files, outFile{Role: f.Role, FileID: r.fileRef(f.FileID), FileUniqueID: r.fileRef(f.FileUniqueID), Width: f.Width, Height: f.Height, Bytes: f.Bytes})
			}
			out.Media[i] = o
		}
	}
	if m.Buttons != nil {
		out.Buttons = make([][]outButton, len(m.Buttons))
		for i, rowb := range m.Buttons {
			if rowb == nil {
				continue
			}
			out.Buttons[i] = make([]outButton, len(rowb))
			for j, b := range rowb {
				out.Buttons[i][j] = outButton{Text: r.text(b.Text), URL: r.linkPtr(b.URL)}
			}
		}
	}
	if o := m.ForwardOrigin; o != nil {
		id := originIdent(*o)
		out.ForwardOrigin = &outOrigin{Type: o.Type, Name: r.nameOf(id, o.Name), Username: r.usernameOf(id, o.Username)}
	}
	if m.Reply != nil {
		out.Reply = r.message(m.Reply)
	}
	return out
}

func (r *row) entities(es []material.Entity) []outEntity {
	if es == nil {
		return nil
	}
	out := make([]outEntity, len(es))
	for i, e := range es {
		out[i] = outEntity{Type: e.Type, Offset: e.Offset, Length: e.Length, URL: r.link(e.URL), User: r.personPtr(e.User), CustomEmojiID: e.CustomEmojiID}
	}
	return out
}

func (r *row) step(s records.Step) any {
	if _, ok := nodes.Get(s.Kind); !ok {
		return outUnknownStep{NodeID: s.NodeID, Kind: s.Kind, Name: r.text(s.Name), Status: s.Status}
	}
	out := outStep{NodeID: s.NodeID, Kind: s.Kind, Name: r.text(s.Name), StartedAt: s.StartedAt, DurationMS: s.DurationMS,
		Status: s.Status, Port: s.Port, Error: stepError(s.Error), Stop: s.Stop, Held: s.Held}
	if d := s.Decision; d != nil {
		out.Decision = r.decision(s.NodeID, d)
	}
	if c := s.Condition; c != nil {
		out.Condition = &outCondition{Expr: r.text(c.Expr), Result: c.Result, Reads: r.reads(c.Reads), Error: exprIssue(c.Error)}
	}
	if a := s.Action; a != nil {
		out.Action = r.action(a)
	}
	if l := s.Labels; l != nil {
		out.Labels = &outStepLabels{Added: r.texts(l.Added), Dropped: r.texts(l.Dropped)}
	}
	if rc := s.Record; rc != nil {
		out.Record = &outStepRecord{WouldRecord: rc.WouldRecord, Labels: r.texts(rc.Labels), ImageStorage: rc.ImageStorage, Downgraded: rc.Downgraded}
	}
	if k := s.KV; k != nil {
		out.KV = r.kv(k)
	}
	return out
}

func (r *row) kv(k *records.KVStep) *outKV {
	out := &outKV{Op: k.Op, Args: make(map[string]string, len(k.Args)), Write: k.Write, DryRun: k.DryRun, WaitedMS: k.WaitedMS, Error: exprIssue(k.Error)}
	for name, v := range k.Args {
		out.Args[name] = r.text(v)
	}
	if res := k.Result; res != nil {
		out.Result = &outKVResult{Exists: res.Exists, Value: r.textValue(res.Value), OK: res.OK, Full: res.Full}
	}
	return out
}

func (r *row) decision(nodeID string, d *records.DecisionStep) *outDecision {
	out := &outDecision{Requests: d.Requests, Material: r.material(d.Material), Attempts: attempts(d.Attempts), Questions: r.questions(nodeID)}
	if d.Answers != nil {
		out.Answers = make(map[string]outAnswer, len(d.Answers))
		for k, a := range d.Answers {
			out.Answers[k] = outAnswer{Yes: a.Yes, Choice: a.Choice, Uncertain: a.Uncertain, Probability: a.Probability, Probabilities: a.Probabilities, Confidence: a.Confidence}
		}
	}
	if d.Missing != nil {
		out.Missing = make([]outMissing, len(d.Missing))
		for i, m := range d.Missing {
			out.Missing[i] = outMissing{Kind: m.Kind, Status: m.Status}
		}
	}
	if im := d.Images; im != nil {
		out.Images = &outDecisionImages{Reason: im.Reason}
		if im.Sent != nil {
			out.Images.Sent = make([]outSentImage, len(im.Sent))
			out.Images.Sent = out.Images.Sent[:0]
			for _, s := range im.Sent {
				if !r.dropped[s.Image] {
					out.Images.Sent = append(out.Images.Sent, outSentImage{Ref: s.Ref, Image: s.Image})
				}
			}
		}
	}
	return out
}

func attempts(as []records.Attempt) []outAttempt {
	if as == nil {
		return nil
	}
	out := make([]outAttempt, len(as))
	for i, a := range as {
		out[i] = outAttempt{StartedAt: a.StartedAt, DurationMS: a.DurationMS, WaitedMS: a.WaitedMS, Outcome: reasonCode(a.Outcome),
			Requests: a.Requests, RetryAfterMS: a.RetryAfterMS, Stop: a.Stop}
	}
	return out
}

func exprIssue(e *records.ExprIssue) *outExprIssue {
	if e == nil {
		return nil
	}
	return &outExprIssue{Code: e.Code, From: e.From, To: e.To, Param: e.Param, Field: e.Field}
}

func (r *row) action(a *records.ActionStep) *outAction {
	out := &outAction{Action: a.Action, Result: a.Result, Reason: reasonCode(a.Reason), Effective: a.Effective,
		MessageID: r.messageIDPtr(a.MessageID), Seconds: a.Seconds, Text: r.text(a.Text), Truncated: a.Truncated,
		Reads: r.reads(a.Reads), Error: exprIssue(a.Error), ReplyTo: r.messageIDPtr(a.ReplyTo), DeleteAfter: a.DeleteAfter,
		Attempts: attempts(a.Attempts)}
	if tg := a.Target; tg != nil {
		id := ident{id: tg.ID, hasID: true, name: tg.Name, channel: tg.Channel}
		out.Target = &outTarget{ID: r.idOf(id), Name: r.nameOf(id, tg.Name), Channel: tg.Channel}
		if r.isGroupChat(tg.ID) {
			out.Target.ID, out.Target.Name = r.groupID(tg.ID), r.groupName(tg.Name)
		}
	}
	if a.Mentions != nil {
		out.Mentions = []outMention{}
		for _, m := range a.Mentions {
			if m.Source != actions.MentionEvent {
				continue
			}
			id := ident{id: m.ID, hasID: true, username: m.Username, name: m.Name, channel: m.Channel}
			u := m.Username
			if u != "" {
				u = *r.usernameOf(id, &u)
			}
			out.Mentions = append(out.Mentions, outMention{ID: r.idOf(id), Name: r.nameOf(id, m.Name), Username: u, Channel: m.Channel})
		}
	}
	return out
}

func (r *row) reads(rs []records.Read) []outRead {
	if rs == nil {
		return nil
	}
	out := make([]outRead, len(rs))
	for i, rd := range rs {
		out[i] = outRead{Path: rd.Path, Nil: rd.Nil, NilAt: rd.NilAt}
		if rd.Value == nil {
			continue
		}
		if class, ok := classifyRead(r.graph, rd.Path); ok {
			if v, keep := r.readValue(class, readVar(rd.Path), rd.Value); keep {
				out[i].Value = v
			}
		}
	}
	return out
}
