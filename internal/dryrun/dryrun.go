package dryrun

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/runner"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	ReasonBlueprintNotFound   = "blueprint_not_found"
	ReasonSampleNotFound      = "sample_not_found"
	ReasonSampleEventMismatch = "sample_event_mismatch"
	ReasonSampleInvalid       = "sample_invalid"
	ReasonRateLimited         = "dry_run_rate_limited"
	ReasonUnavailable         = "dry_run_unavailable"
)

type Error struct {
	Reason     string
	RetryAfter time.Duration
}

func (e *Error) Error() string { return "dryrun: " + e.Reason }

type Blueprints interface {
	CheckGraph(ctx context.Context, groupID int64, g blueprint.Graph) (blueprint.Validation, error)
	DryRunPerMinute(ctx context.Context) (int, error)
}

type Records interface {
	GetRecord(ctx context.Context, groupID, id int64) (*store.ExecutionRecord, *records.Trace, error)
	GetTrace(ctx context.Context, blueprintID int64, traceID string) (*records.Trace, error)
}

type Images interface {
	Read(ctx context.Context, groupID int64, key string) ([]byte, error)
}

type Groups interface {
	ServiceState(ctx context.Context, g *store.Group) (groups.ServiceState, error)
}

type Runner interface {
	DryRun(ctx context.Context, in runner.DryRunInput) records.Trace
}

type Options struct {
	DB         *gorm.DB
	KV         *kv.Store
	Blueprints Blueprints
	Records    Records
	Images     Images
	Runner     Runner
	Groups     Groups
	BotID      int64
	Clock      func() time.Time
}

type Service struct{ o Options }

func New(o Options) *Service {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	return &Service{o: o}
}

type Sample struct {
	RecordID  *int64
	TraceID   *string
	Form      *Form
	FormEvent string
	RunAt     *int64
}

func (s *Service) Run(ctx context.Context, groupID, blueprintID int64, saver blueprint.SaverInfo, g blueprint.Graph, sample Sample, images [][]byte) (records.Trace, error) {
	grp, err := store.GetGroup(ctx, s.o.DB, groupID)
	if err != nil {
		return records.Trace{}, err
	}
	b, err := store.GetBlueprint(ctx, s.o.DB, groupID, blueprintID)
	if errors.Is(err, store.ErrNotFound) {
		return records.Trace{}, &Error{Reason: ReasonBlueprintNotFound}
	}
	if err != nil {
		return records.Trace{}, err
	}
	val, err := s.o.Blueprints.CheckGraph(ctx, groupID, g)
	if err != nil {
		return records.Trace{}, err
	}
	if len(val.Errors) > 0 {
		return records.Trace{}, &blueprint.OpError{Reason: blueprint.ReasonGraphInvalid, Fields: val.Errors}
	}
	in, err := s.sample(ctx, grp, b, graphEvent(g), sample, images)
	if err != nil {
		return records.Trace{}, err
	}
	// 限频放在校验和样例之后：图有错、样例不对的请求没花钱，不占次数。Valkey 不可用时拒绝，
	// 和发送消息的限频（不可用时放行）方向相反，因为试跑要花上游的钱。
	limit, err := s.o.Blueprints.DryRunPerMinute(ctx)
	if err != nil {
		return records.Trace{}, err
	}
	ok, retry, err := s.o.KV.AllowKey(ctx, kv.DryRateKey(groupID), limit, time.Minute)
	if err != nil {
		return records.Trace{}, &Error{Reason: ReasonUnavailable}
	}
	if !ok {
		return records.Trace{}, &Error{Reason: ReasonRateLimited, RetryAfter: retry}
	}
	pending, err := s.pending(ctx, grp, b, g, saver)
	if err != nil {
		return records.Trace{}, err
	}
	in.Group, in.Blueprint, in.Graph, in.Pending = grp, b, &g, pending
	if sample.RunAt != nil {
		in.RunAt = *sample.RunAt
	}
	return s.o.Runner.DryRun(ctx, in), nil
}

func (s *Service) pending(ctx context.Context, grp *store.Group, b *store.Blueprint, g blueprint.Graph, saver blueprint.SaverInfo) ([]string, error) {
	var prev *blueprint.Graph
	var prevPending []string
	v, err := store.GetVersion(ctx, s.o.DB, grp.ID, b.ID, b.CurrentVersion)
	switch {
	case errors.Is(err, store.ErrNotFound):
	case err != nil:
		return nil, err
	default:
		pg, err := blueprint.DecodeGraph(v.Graph)
		if err != nil {
			return nil, err
		}
		if prevPending, err = blueprint.DecodePending(v.PendingSendNodes); err != nil {
			return nil, err
		}
		prev = &pg
	}
	return blueprint.PendingAfterSave(prev, prevPending, g, saver.Saver(grp.SendNodesDelegation)), nil
}

func graphEvent(g blueprint.Graph) string {
	k, _ := nodes.Get(nodes.KindEventSource)
	for _, n := range g.Nodes {
		if n.Kind != nodes.KindEventSource {
			continue
		}
		if c, errs := k.ParseConfig(n.Config, nil); len(errs) == 0 {
			if sc, ok := c.(*nodes.EventSourceConfig); ok {
				return sc.Event
			}
		}
		return ""
	}
	return ""
}
