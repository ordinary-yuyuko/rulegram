package blueprint

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	MaxFolders     = 20
	MaxName        = 32
	MaxDescription = 200
)

const (
	OnFailureContinue = "continue"
	OnFailureStop     = "stop"
)

const DefaultSourceName = "消息源"

const (
	defaultDebugDuration = 24 * time.Hour
	defaultGCGrace       = time.Hour
)

type LLMUpstreams interface {
	nodes.Checker
	ListForGroup(ctx context.Context, groupID int64) (llmupstreams.GroupLLMUpstreamsView, error)
}

type Options struct {
	DB            *gorm.DB
	LLMUpstreams  LLMUpstreams
	Grants        *grants.Service
	Clock         func() time.Time
	DebugDuration time.Duration
	GCGrace       time.Duration
	Log           *slog.Logger
}

type Service struct {
	o Options
}

func New(o Options) *Service {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.DebugDuration == 0 {
		o.DebugDuration = defaultDebugDuration
	}
	if o.GCGrace == 0 {
		o.GCGrace = defaultGCGrace
	}
	return &Service{o: o}
}

func (s *Service) now() time.Time { return s.o.Clock().UTC() }

func (s *Service) grantsFor(ctx context.Context, groupID int64) (grants.Set, error) {
	gs, _, err := s.groupState(ctx, groupID)
	return gs, err
}

func (s *Service) groupState(ctx context.Context, groupID int64) (grants.Set, bool, error) {
	grp, err := store.GetGroup(ctx, s.o.DB, groupID)
	if err != nil {
		return grants.Set{}, false, err
	}
	gs := s.o.Grants
	if gs == nil {
		gs = grants.New(s.o.DB)
	}
	set, err := gs.For(ctx, grp)
	return set, grp.KVDisabled, err
}

func (s *Service) checker() nodes.Checker {
	if s.o.LLMUpstreams == nil {
		return nil
	}
	return s.o.LLMUpstreams
}

func ValidName(name string) string {
	switch {
	case name == "":
		return nodes.CodeRequired
	case !utf8.ValidString(name):
		return nodes.CodeInvalidChars
	case utf8.RuneCountInString(name) > MaxName:
		return nodes.CodeTooLong
	}
	if strings.IndexFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return nodes.CodeInvalidChars
	}
	return ""
}

func ValidDescription(d string) string {
	switch {
	case !utf8.ValidString(d):
		return nodes.CodeInvalidChars
	case utf8.RuneCountInString(d) > MaxDescription:
		return nodes.CodeTooLong
	}
	if strings.IndexFunc(d, unicode.IsControl) >= 0 {
		return nodes.CodeInvalidChars
	}
	return ""
}

type Actor struct {
	TelegramID  int64
	DisplayName *string
}

func (s *Service) actors(ctx context.Context, ids ...int64) (func(int64) Actor, error) {
	names, err := store.GetUserDisplayNames(ctx, s.o.DB, ids)
	if err != nil {
		return nil, err
	}
	return func(id int64) Actor {
		a := Actor{TelegramID: id}
		if n, ok := names[id]; ok {
			a.DisplayName = &n
		}
		return a
	}, nil
}

func invalid(field, code string) *OpError {
	return &OpError{Reason: ReasonInvalidInput, Fields: []FieldError{{Field: field, Code: code}}}
}

func (s *Service) EffectiveBlueprintLimit(ctx context.Context, g *store.Group) (int, bool, error) {
	return effectiveLimit(ctx, s.o.DB, g)
}

func effectiveLimit(ctx context.Context, db *gorm.DB, g *store.Group) (int, bool, error) {
	if g.BlueprintLimit != nil {
		return *g.BlueprintLimit, true, nil
	}
	n, err := store.GetBlueprintGroupLimit(ctx, db)
	return n, false, err
}
