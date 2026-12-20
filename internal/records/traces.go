package records

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type TraceSummary struct {
	ID         string     `json:"id"`
	StartedAt  time.Time  `json:"started_at"`
	Outcome    string     `json:"outcome"`
	KeptFor    string     `json:"kept_for"`
	Edited     bool       `json:"edited"`
	Recorded   bool       `json:"recorded"`
	FailedNode *string    `json:"failed_node"`
	Error      *StepError `json:"error"`
}

func (s *Service) WriteTrace(ctx context.Context, t Trace, keptFor string) error {
	t.KeptFor = keptFor
	if t.Records == nil {
		t.Records = []RecordHit{}
	}
	b, err := json.Marshal(t)
	if err != nil {
		return fmt.Errorf("trace: %w", err)
	}
	return s.o.KV.PutTrace(ctx, t.BlueprintID, t.ID, b, s.o.Clock(), s.o.TraceTTL, s.o.TraceCap)
}

func (s *Service) ListTraces(ctx context.Context, blueprintID int64, offset, limit int) ([]TraceSummary, int, error) {
	raws, err := s.o.KV.RecentTraces(ctx, blueprintID, s.o.TraceCap)
	if err != nil {
		return nil, 0, err
	}
	out := make([]TraceSummary, 0, len(raws))
	for _, b := range raws {
		t, err := DecodeTrace(b)
		if err != nil {
			s.o.Log.Warn("trace decode failed", "blueprint_id", blueprintID, "err", err)
			continue
		}
		ts := TraceSummary{ID: t.ID, StartedAt: t.StartedAt, Outcome: t.Outcome, KeptFor: t.KeptFor, Edited: t.Edited, Recorded: len(t.Records) > 0}
		for _, st := range t.Steps {
			if st.Status == StatusFailed {
				id := st.NodeID
				ts.FailedNode, ts.Error = &id, st.Error
				break
			}
		}
		if ts.Error == nil && t.Error != nil {
			ts.Error = t.Error
		}
		out = append(out, ts)
	}
	total := len(out)
	if offset >= total {
		return []TraceSummary{}, total, nil
	}
	return out[offset:min(total, offset+limit)], total, nil
}

func (s *Service) GetTrace(ctx context.Context, blueprintID int64, traceID string) (*Trace, error) {
	b, ok, err := s.o.KV.TraceInSet(ctx, blueprintID, traceID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, store.ErrNotFound
	}
	t, err := DecodeTrace(b)
	if err != nil {
		return nil, fmt.Errorf("trace %s: %w", traceID, err)
	}
	return &t, nil
}

func DecodeTrace(b []byte) (Trace, error) {
	var t Trace
	if err := json.Unmarshal(b, &t); err != nil {
		return Trace{}, err
	}
	switch t.V {
	case TraceVersion:
	case 1:
		var old struct {
			Record *RecordHit `json:"record"`
		}
		if err := json.Unmarshal(b, &old); err != nil {
			return Trace{}, err
		}
		if old.Record != nil {
			t.Records = []RecordHit{*old.Record}
		}
		if t.Outcome == "recorded" {
			t.Outcome = OutcomeEnded
		}
		t.V = TraceVersion
	default:
		return Trace{}, fmt.Errorf("trace version %d not supported", t.V)
	}
	if t.Records == nil {
		t.Records = []RecordHit{}
	}
	return t, nil
}
