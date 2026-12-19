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

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/material"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
	"github.com/ordinary-yuyuko/rulegram/internal/queue"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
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

type Accepter interface {
	Accept(ctx context.Context, chatID int64, snap material.Snapshot) error
}

type Groups interface {
	IsServing(ctx context.Context, g *store.Group) (bool, error)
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

func (s *Service) Accept(ctx context.Context, chatID int64, snap material.Snapshot) error {
	// Accept runs inside the bot's per-group update queue; a slow call backs up into update polling, so it bounds itself.
	ctx, cancel := context.WithTimeout(ctx, s.o.Timeout)
	defer cancel()

	m := snap.Message
	if snap.Event != material.EventMessage || m == nil {
		return nil
	}
	g, err := store.GetGroupByChatID(ctx, s.o.DB, chatID)
	if errors.Is(err, store.ErrNotFound) {
		s.drop(chatID, 0, m.ID, ReasonNotServing)
		return nil
	}
	if err != nil {
		return err
	}
	serving, err := s.o.Groups.IsServing(ctx, g)
	if err != nil {
		return err
	}
	if !serving {
		s.drop(chatID, g.ID, m.ID, ReasonNotServing)
		return nil
	}

	cands, err := s.o.Blueprints(ctx, g.ID, snap.Event)
	if err != nil {
		return err
	}
	if len(cands) == 0 {
		s.drop(chatID, g.ID, m.ID, ReasonNoBlueprint)
		return nil
	}

	needAdmins := false
	for _, c := range cands {
		needAdmins = needAdmins || c.SourceConfig.Exclude.Admins
	}
	facts, err := s.messageFacts(ctx, g, m, needAdmins)
	if err != nil {
		return err
	}
	edited := m.EditDate != 0
	accepted := false
	for _, c := range cands {
		if !blueprint.Excluded(c.SourceConfig, facts, edited) {
			accepted = true
			break
		}
	}
	if !accepted {
		s.drop(chatID, g.ID, m.ID, ReasonExcluded)
		return nil
	}

	seen := kv.SeenMsgKey(g.ID, int64(m.ID), int64(m.EditDate))
	fresh, err := s.o.KV.SetNX(ctx, seen, s.o.DedupTTL)
	if err != nil {
		return err
	}
	if !fresh {
		s.drop(chatID, g.ID, m.ID, ReasonDuplicate)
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
		s.fail(ctx, seen, g.ID, m.ID, ReasonStageFailed, err)
		return nil
	}
	t := queue.Task{ID: taskID, Payload: queue.EventPayload{TaskID: taskID, GroupID: g.ID, Trigger: TriggerAuto}}
	if err := s.o.Queue.Enqueue(ctx, t); err != nil {
		s.fail(ctx, seen, g.ID, m.ID, ReasonEnqueueFailed, err)
	}
	return nil
}

func (s *Service) messageFacts(ctx context.Context, g *store.Group, m *material.Message, needAdmins bool) (nodes.Facts, error) {
	f := nodes.MessageFacts{AutomaticForward: m.IsAutomaticForward}
	switch {
	case m.SenderChat != nil:
		f.SenderIsAdmin = m.SenderChat.ID == g.ChatID
	case m.From != nil:
		f.SenderIsBot = m.From.IsBot
		if needAdmins {
			_, err := store.GetGroupAdmin(ctx, s.o.DB, g.ID, m.From.ID)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return nodes.Facts{}, err
			}
			f.SenderIsAdmin = err == nil
		}
	}
	return nodes.Facts{Message: &f}, nil
}

func (s *Service) drop(chatID, groupID int64, msgID int, reason string) {
	s.o.Log.Debug("intake dropped event", "chat_id", chatID, "group_id", groupID, "message_id", msgID, "reason", reason)
}

func (s *Service) fail(ctx context.Context, seen string, groupID int64, msgID int, reason string, err error) {
	if derr := s.o.KV.Del(context.WithoutCancel(ctx), seen); derr != nil {
		s.o.Log.Warn("intake release dedup key failed", "group_id", groupID, "message_id", msgID, "err", derr)
	}
	s.o.Log.Warn("intake failed", "group_id", groupID, "message_id", msgID, "step", reason, "err", err)
}

func newTaskID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
