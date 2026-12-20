package nodes

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/llmclient"
	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/material"
)

const (
	MaxNodes        = 50
	MaxQuestions    = 20
	MinOptions      = 2
	MaxOptions      = llmclient.MaxOptions
	MaxInstructions = 1000
	MaxName         = 32
)

const (
	KindEventSource = "event_source"
	KindDecision    = "decision"
	KindRecordSink  = "record_sink"
	KindStop        = "stop"
)

const (
	PortIn  = "in"
	PortOut = "out"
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
	Path string
	Code string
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
	SenderProfile(ctx context.Context) ProfileLookup
	Invoke(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error)
	Output(nodeID string) (StepOutput, bool)
	StopFolder()
	TaskID() string
	GroupID() int64
}

type StepOutput struct {
	Decision *DecisionOutput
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
}

type Missing struct {
	Kind   string
	Status string
}

type Kind interface {
	Name() string
	ParseConfig(raw json.RawMessage, src *EventSourceConfig) (Config, []FieldError)
	Inputs(Config) []string
	Outputs(Config) []string
	Warnings(ctx context.Context, chk Checker, groupID int64, c Config) []Warning
	Run(ctx context.Context, env Env, c Config) (port string, out StepOutput, err error)
}

var registry = []Kind{eventSource{}, decision{}, recordSink{}, stop{}}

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
