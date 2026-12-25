package llmupstreams

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/backoff"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/secrets"
)

const (
	ReasonInvalidInput     = "invalid_input"
	ReasonNameTaken        = "name_taken"
	ReasonKeyWillBeCleared = "key_will_be_cleared"
	ReasonTemplateInUse    = "template_in_use"
	ReasonLimitReached     = "limit_reached"
	ReasonInUse            = "in_use"
)

const (
	CodeRequired            = "required"
	CodeTooLong             = "too_long"
	CodeInvalidChars        = "invalid_chars"
	CodeInvalidURL          = "invalid_url"
	CodeNotObject           = "not_object"
	CodeTooLarge            = "too_large"
	CodeProtectedField      = "protected_field"
	CodeNotSupported        = "not_supported"
	CodeTemplateUnavailable = "template_unavailable"
	CodeOutOfRange          = "out_of_range"
	CodeAllUnlimited        = "all_unlimited"
)

const (
	defaultTestCooldown = 5 * time.Second
	defaultToolModeTTL  = 24 * time.Hour
)

type FieldError struct {
	Field string
	Code  string
}

type OpError struct {
	Reason string
	Fields []FieldError
	Msg    string
}

func (e *OpError) Error() string {
	var b strings.Builder
	b.WriteString(e.Reason)
	if e.Msg != "" {
		b.WriteString(": ")
		b.WriteString(e.Msg)
	}
	for _, f := range e.Fields {
		b.WriteString(" [")
		b.WriteString(f.Field)
		b.WriteString(" ")
		b.WriteString(f.Code)
		b.WriteString("]")
	}
	return b.String()
}

type NodeRef struct {
	BlueprintID   int64
	NodeID        string
	BlueprintName string
	NodeName      string
}

type NodeUsage interface {
	GroupLLMUpstreamUsers(ctx context.Context, groupID, groupLLMUpstreamID int64) ([]NodeRef, error)
}

type noNodeUsage struct{}

func (noNodeUsage) GroupLLMUpstreamUsers(context.Context, int64, int64) ([]NodeRef, error) {
	return nil, nil
}

var NoNodeUsage NodeUsage = noNodeUsage{}

type Options struct {
	DB           *gorm.DB
	KV           *kv.Store
	Upstream     *llmclient.Client
	Key          secrets.Key
	Clock        func() time.Time
	Log          *slog.Logger
	TestCooldown time.Duration
	ToolModeTTL  time.Duration
	NodeUsage    NodeUsage
	Defaults     Effective
	TaskTimeout  time.Duration
	Location     *time.Location
	Sleep        backoff.Sleeper
}

type Service struct {
	o         Options
	idCache   identityCache
	byokCache byokCache
}

func New(o Options) *Service {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.TestCooldown == 0 {
		o.TestCooldown = defaultTestCooldown
	}
	if o.ToolModeTTL == 0 {
		o.ToolModeTTL = defaultToolModeTTL
	}
	if o.NodeUsage == nil {
		o.NodeUsage = NoNodeUsage
	}
	if o.Location == nil {
		o.Location = time.UTC
	}
	if o.Sleep == nil {
		o.Sleep = backoff.Sleep
	}
	return &Service{o: o}
}

func inUseError(refs []NodeRef) *OpError {
	e := &OpError{Reason: ReasonInUse}
	for _, r := range refs {
		e.Fields = append(e.Fields, FieldError{
			Field: "blueprints/" + strconv.FormatInt(r.BlueprintID, 10) + "/nodes/" + r.NodeID,
			Code:  r.BlueprintName + " / " + r.NodeName,
		})
	}
	return e
}
