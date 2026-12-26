package nodes

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/condexpr"
	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/material"
)

const (
	MaxNodes        = 50
	MaxQuestions    = 20
	MinOptions      = 2
	MaxOptions      = llmclient.MaxOptions
	MaxInstructions = 1000
	MaxName         = 32
	MaxRef          = 32

	MaxNodeDescription = 120
)

const (
	KindEventSource = "event_source"
	KindDecision    = "decision"
	KindRecordSink  = "record_sink"
	KindStop        = "stop"
	KindCondition   = "condition"
	KindAddLabels   = "add_labels"
	KindKVRead      = "kv_read"
	KindKVWrite     = "kv_write"
)

const (
	PortIn     = "in"
	PortOut    = "out"
	PortYes    = "yes"
	PortNo     = "no"
	PortEvent  = "event"
	PortResult = "result"
)

const (
	PortExecIn  = "exec_in"
	PortExecOut = "exec_out"
	PortDataIn  = "data_in"
	PortVar     = "var"
)

const (
	TypeMessage     = "message"
	TypeMemberJoin  = "member_join"
	TypeJoinRequest = "join_request"
	TypeParticipant = "participant"
	TypeDecision    = "decision"
	TypeEvent       = "event"
	TypeRef         = "ref"
	TypeKV          = "kv"
)

const (
	VarMessage      = "message"
	VarSender       = "sender"
	VarReplyMessage = "reply_message"
	VarReplySender  = "reply_sender"
	VarMemberJoin   = "member_join"
	VarMember       = "member"
	VarInviter      = "inviter"
	VarJoinRequest  = "join_request"
	VarApplicant    = "applicant"
)

const (
	CodeRequired         = "required"
	CodeTooLong          = "too_long"
	CodeTooMany          = "too_many"
	CodeInvalidChars     = "invalid_chars"
	CodeDuplicate        = "duplicate"
	CodeOutOfRange       = "out_of_range"
	CodeNotApplicable    = "not_applicable"
	CodeNotObject        = "not_object"
	CodeUnknownValue     = "unknown_value"
	CodeMaterialMismatch = "material_mismatch"
)

type Config any

type FieldError struct {
	Path   string
	Code   string
	From   *int
	To     *int
	Param  string
	Detail string
}

type Port struct {
	Name     string
	Kind     string
	Type     string
	Required bool
}

type Source struct {
	Ref    string
	Config *EventSourceConfig
}

type Value any

type MessageValue struct {
	Message *material.Message
	Current bool
}

type JoinValue struct {
	Join *material.Join
}

type JoinRequestValue struct {
	JoinRequest *material.JoinRequest
}

type ParticipantValue struct {
	ID        int64
	Name      string
	Username  string
	IsBot     bool
	IsPremium bool
	IsChannel bool
	Bio       *string

	PersonalChannel *PersonalChannel
	ChannelLooked   bool

	IsAdmin     bool
	AdminLooked bool
}

type PersonalChannel struct {
	ID          int64
	Title       string
	Username    string
	Subscribers int64
	Description string
}

type DecisionValue struct {
	Protocol  string
	Questions []Question
	Answers   map[string]llmclient.Answer
}

type Result struct {
	Port string
	Vars map[string]Value
	Step StepOutput
}

type Warning struct {
	Code string
}

type Checker interface {
	Check(ctx context.Context, groupID int64, ref llmupstreams.LLMUpstreamRef, m llmupstreams.ModelChoice) (llmupstreams.NodeCheck, error)
}

type ProfileLookup struct {
	Data      *material.Profile
	Status    string
	FromCache bool
	FetchedAt time.Time
}

type Env interface {
	Snapshot() material.Snapshot
	Profile(ctx context.Context, target int64) ProfileLookup
	PersonalChannel(ctx context.Context, p ParticipantValue) *PersonalChannel
	Enrich(ctx context.Context, snap material.Snapshot, blocks []string, ref llmupstreams.LLMUpstreamRef) Enriched
	Invoke(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error)
	StopFolder()
	TaskID() string
	GroupID() int64
	Act(ctx context.Context, req actions.Request) actions.Result
	Group() GroupInfo
	Admins(ctx context.Context) ([]Admin, error)
	Deleted(messageID int) bool
	RecordURL() string
	KV(ctx context.Context, req KVRequest) (KVOutcome, error)
	RunAt() int64
}

type KVRequest struct {
	Cmd     groupkv.Command
	Args    [][]byte
	MaxWait time.Duration
}

type KVOutcome struct {
	Result groupkv.Result
	Waited time.Duration
	DryRun bool
}

type Enriched struct {
	Extra    material.Extra
	Missing  []Missing
	Images   []llmclient.Image
	Used     map[string]string
	NoImages string
}

const ReasonLLMUpstreamDisallowsImages = "llm_upstream_disallows_images"

type ImagesOutput struct {
	Sent   []SentImage
	Reason string
}

type SentImage struct {
	Ref   string
	Image string
}

type GroupInfo struct {
	ID     int64
	ChatID int64
	Type   string
	Title  string
}

type Admin struct {
	TgID     int64
	Name     string
	Username string
	Type     string
	Language string
}

type ActionError struct {
	Reason string
	Raw    string
}

func (e *ActionError) Error() string { return "nodes: action failed: " + e.Reason }

type StepOutput struct {
	Decision  *DecisionOutput
	Condition *ConditionOutput
	Action    *ActionTrace
	Images    *ImagesOutput
	Labels    []string
	KV        *KVTrace
}

type ActionTrace struct {
	Action      string
	Result      string
	Reason      string
	Raw         string
	Effective   string
	Target      *actions.Target
	MessageID   *int
	Seconds     *int
	Text        string
	Truncated   bool
	Reads       []condexpr.Read
	Error       *condexpr.Issue
	Mentions    []actions.Mention
	ReplyTo     *int
	DeleteAfter *int
	Recipients  []actions.RecipientResult
	Attempts    []actions.Attempt
}

type DecisionOutput struct {
	LLMUpstream       llmupstreams.LLMUpstreamRef
	LLMUpstreamName   string
	Model             string
	KeyType           string
	Requests          int
	InputTokens       *int64
	OutputTokens      *int64
	Duration          time.Duration
	Material          json.RawMessage
	Response          json.RawMessage
	ResponseTruncated bool
	Answers           map[string]llmclient.Answer
	Missing           []Missing
	Attempts          []llmupstreams.Attempt
	QuotaResetAt      *time.Time
}

type Missing struct {
	Kind   string
	Status string
}

type Kind interface {
	Name() string
	RefPrefix() string
	ParseConfig(raw json.RawMessage, src *Source) (Config, []FieldError)
	Ports(c Config) []Port
	AcceptsNil() bool
	Shape(c Config, protocol string) (condexpr.Shape, bool)
	RefVar(first string) string
	Warnings(ctx context.Context, chk Checker, groupID int64, c Config) []Warning
	Run(ctx context.Context, env Env, c Config, in map[string]Value) (Result, error)
}

var registry = []Kind{eventSource{}, decision{}, condition{}, addLabels{}, recordSink{}, stop{},
	actionNode{kind: KindDeleteMessage, input: PortMessage, typ: TypeMessage},
	actionNode{kind: KindKick, input: PortParticipant, typ: TypeParticipant},
	actionNode{kind: KindBan, input: PortParticipant, typ: TypeParticipant},
	actionNode{kind: KindMute, input: PortParticipant, typ: TypeParticipant},
	actionNode{kind: KindApproveJoinRequest, input: PortJoinRequest, typ: TypeJoinRequest},
	actionNode{kind: KindDeclineJoinRequest, input: PortJoinRequest, typ: TypeJoinRequest},
	sendMessage{},
	dmAdmins{},
	kvNode{kind: KindKVRead},
	kvNode{kind: KindKVWrite, write: true},
}

func ValidNodeDescription(s string) string {
	switch {
	case !utf8.ValidString(s):
		return CodeInvalidChars
	case utf8.RuneCountInString(s) > MaxNodeDescription:
		return CodeTooLong
	}
	if strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return CodeInvalidChars
	}
	return ""
}

type Exporter interface {
	ExportConfig(raw json.RawMessage) (json.RawMessage, error)
}

func ExportConfig(kind string, raw json.RawMessage) (json.RawMessage, error) {
	k, ok := Get(kind)
	if !ok {
		return raw, nil
	}
	e, ok := k.(Exporter)
	if !ok {
		return raw, nil
	}
	return e.ExportConfig(raw)
}

func rawObject(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '{' {
		return nil, false
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(t, &m); err != nil || m == nil {
		return nil, false
	}
	return m, true
}

func encodeObject(m map[string]json.RawMessage) (json.RawMessage, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return json.RawMessage(bytes.TrimRight(b.Bytes(), "\n")), nil
}

func All() []Kind {
	return append([]Kind(nil), registry...)
}

func Get(name string) (Kind, bool) {
	for _, k := range registry {
		if k.Name() == name {
			return k, true
		}
	}
	return nil, false
}
