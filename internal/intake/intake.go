package intake

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/queue"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	ReasonNotServing    = "not_serving"
	ReasonNoBlueprint   = "no_blueprint"
	ReasonExcluded      = "excluded"
	ReasonDuplicate     = "duplicate"
	ReasonStageFailed   = "stage_failed"
	ReasonEnqueueFailed = "enqueue_failed"
)

const TriggerAuto = "auto"

type Source struct {
	BotID int64
}

type Accepter interface {
	Accept(ctx context.Context, src Source, chatID int64, snap material.Snapshot) error
}

type Groups interface {
	ServiceState(ctx context.Context, g *store.Group) (groups.ServiceState, error)
}

type CandidatesFunc func(ctx context.Context, groupID int64, event string) ([]blueprint.Candidate, error)

type Options struct {
	DB         *gorm.DB
	KV         *kv.Store
	Queue      queue.Queue
	Groups     Groups
	Blueprints CandidatesFunc
	Clock      func() time.Time
	StagingTTL time.Duration
	DedupTTL   time.Duration
	Timeout    time.Duration
	Log        *slog.Logger
}

type Staged struct {
	Snapshot   material.Snapshot `json:"snapshot"`
	Facts      nodes.Facts       `json:"facts"`
	AcceptedAt time.Time         `json:"accepted_at"`
}

type Service struct {
	o Options
}

func New(o Options) *Service {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.StagingTTL == 0 {
		o.StagingTTL = time.Hour
	}
	if o.DedupTTL == 0 {
		o.DedupTTL = 24 * time.Hour
	}
	if o.Timeout == 0 {
		o.Timeout = 5 * time.Second
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Blueprints == nil {
		db := o.DB
		o.Blueprints = func(ctx context.Context, groupID int64, event string) ([]blueprint.Candidate, error) {
			return blueprint.Candidates(ctx, db, groupID, event)
		}
	}
	return &Service{o: o}
}

func (s *Service) Accept(ctx context.Context, src Source, chatID int64, snap material.Snapshot) error {
	// Accept runs inside the bot's per-group update queue; a slow call backs up into update polling, so it bounds itself.
	ctx, cancel := context.WithTimeout(ctx, s.o.Timeout)
	defer cancel()

	var (
		evID   int64
		seen   string
		edited bool
	)
	switch {
	case snap.Event == material.EventMessage && snap.Message != nil:
		evID = int64(snap.Message.ID)
		edited = snap.Message.EditDate != 0
	case snap.Event == material.EventMemberJoin && snap.Join != nil:
		evID = snap.Join.Member.ID
	case snap.Event == material.EventJoinRequest && snap.JoinRequest != nil:
		evID = snap.JoinRequest.Applicant.ID
	default:
		return nil
	}
	g, err := store.GetGroupByChatID(ctx, s.o.DB, chatID)
	if errors.Is(err, store.ErrNotFound) {
		s.drop(chatID, 0, evID, ReasonNotServing)
		return nil
	}
	if err != nil {
		return err
	}
	st, err := s.o.Groups.ServiceState(ctx, g)
	if err != nil {
		return err
	}
	if !st.Serving || st.BotID != src.BotID {
		s.drop(chatID, g.ID, evID, ReasonNotServing)
		return nil
	}

	cands, err := s.o.Blueprints(ctx, g.ID, snap.Event)
	if err != nil {
		return err
	}
	if len(cands) == 0 {
		s.drop(chatID, g.ID, evID, ReasonNoBlueprint)
		return nil
	}

	var facts nodes.Facts
	switch {
	case snap.JoinRequest != nil:
		seen = kv.SeenJoinRequestKey(g.ID, snap.JoinRequest.Applicant.ID, int64(snap.JoinRequest.Date))
	case snap.Join != nil:
		facts, err = s.joinFacts(ctx, g, snap.Join)
		seen = kv.SeenJoinKey(g.ID, snap.Join.Member.ID, int64(snap.Join.Date))
	default:
		facts, err = s.messageFacts(ctx, g, snap.Message)
		seen = kv.SeenMsgKey(g.ID, st.BotID, int64(snap.Message.ID), int64(snap.Message.EditDate))
	}
	if err != nil {
		return err
	}
	accepted := false
	for _, c := range cands {
		if !blueprint.Excluded(c.SourceConfig, facts, edited) {
			accepted = true
			break
		}
	}
	if !accepted {
		s.drop(chatID, g.ID, evID, ReasonExcluded)
		return nil
	}

	fresh, err := s.o.KV.SetNX(ctx, seen, s.o.DedupTTL)
	if err != nil {
		return err
	}
	if !fresh {
		s.drop(chatID, g.ID, evID, ReasonDuplicate)
		return nil
	}

	taskID, err := newTaskID()
	if err == nil {
		var raw []byte
		raw, err = json.Marshal(Staged{Snapshot: snap, Facts: facts, AcceptedAt: s.o.Clock().UTC().Truncate(time.Millisecond)})
		if err == nil {
			err = s.o.KV.SetJSON(ctx, kv.TaskKey(taskID), raw, s.o.StagingTTL)
		}
	}
	if err != nil {
		s.fail(ctx, seen, g.ID, evID, ReasonStageFailed, err)
		return nil
	}
	payload, err := json.Marshal(queue.EventPayload{TaskID: taskID, GroupID: g.ID, Trigger: TriggerAuto, BotID: st.BotID, Epoch: st.Epoch})
	if err == nil {
		err = s.o.Queue.Enqueue(ctx, queue.Task{ID: taskID, Type: queue.TaskTypeEvent, Payload: payload})
	}
	if err != nil {
		s.fail(ctx, seen, g.ID, evID, ReasonEnqueueFailed, err)
	}
	return nil
}

func (s *Service) messageFacts(ctx context.Context, g *store.Group, m *material.Message) (nodes.Facts, error) {
	f := nodes.MessageFacts{AutomaticForward: m.IsAutomaticForward}
	switch {
	case m.SenderChat != nil:
		f.SenderIsAdmin = m.SenderChat.ID == g.ChatID
	case m.From != nil:
		f.SenderIsBot = m.From.IsBot
		_, err := store.GetGroupAdmin(ctx, s.o.DB, g.ID, m.From.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nodes.Facts{}, err
		}
		f.SenderIsAdmin = err == nil
	}
	return nodes.Facts{Message: &f}, nil
}

func (s *Service) joinFacts(ctx context.Context, g *store.Group, j *material.Join) (nodes.Facts, error) {
	f := nodes.JoinFacts{MemberIsBot: j.Member.IsBot}
	if material.JoinMethod(*j) == material.JoinByAdded {
		_, err := store.GetGroupAdmin(ctx, s.o.DB, g.ID, j.Actor.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nodes.Facts{}, err
		}
		f.AddedByAdmin = err == nil
	}
	return nodes.Facts{Join: &f}, nil
}

func (s *Service) drop(chatID, groupID, eventID int64, reason string) {
	s.o.Log.Debug("intake dropped event", "chat_id", chatID, "group_id", groupID, "event_id", eventID, "reason", reason)
}

func (s *Service) fail(ctx context.Context, seen string, groupID, eventID int64, reason string, err error) {
	if derr := s.o.KV.Del(context.WithoutCancel(ctx), seen); derr != nil {
		s.o.Log.WarnContext(ctx, "intake release dedup key failed", "group_id", groupID, "event_id", eventID, "err", derr)
	}
	s.o.Log.WarnContext(ctx, "intake failed", "group_id", groupID, "event_id", eventID, "step", reason, "err", err)
}

func newTaskID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
