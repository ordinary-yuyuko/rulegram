package groups

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
)

// Observe is the only writer of groups and group_admins, except the service bot binding and the
// group switches, which have their own column writers; it is also the place where blocked joins
// create admission requests. Effects run after commit; their failures are only logged.
func (s *Service) Observe(ctx context.Context, obs Observation) error {
	var res Result
	var notices []Notice
	var err error
	for range 2 {
		res, notices, err = s.observeTx(ctx, obs)
		if !errors.Is(err, errInsertRace) {
			break
		}
	}
	if err != nil {
		return err
	}
	for _, n := range notices {
		n.Send(ctx)
	}
	s.runEffects(ctx, obs.ChatID, res.Effects)
	return nil
}

var errInsertRace = errors.New("group inserted concurrently")

// The row lock taken before this write-back does not exist on SQLite, so a whole-row write from a
// stale read would undo a binding change or a switch committed in between; those columns are only
// ever written by name through their own functions.
var writeBackOmit = []string{"service_bot_kind", "service_bot_id", "service_bot_epoch", "unbound_reason", "unbound_at",
	"service_bot_down_since", "service_bot_delegation", "send_nodes_delegation"}

func (s *Service) observeTx(ctx context.Context, obs Observation) (Result, []Notice, error) {
	var res Result
	var notices []Notice
	now := s.now()
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var mode string
		var err error
		joining := obs.Present != nil && *obs.Present
		if joining {
			// Joins and switching to allowlist mode both lock the mode row, so a group cannot slip in
			// between the switch reading the present groups and committing the mode.
			mode, err = store.LockAccessMode(ctx, tx)
		} else {
			var st store.InstanceSetting
			st, err = store.GetAccessMode(ctx, tx)
			mode = st.Value
		}
		if err != nil {
			return err
		}
		cur, err := store.LockGroupByChatID(ctx, tx, obs.ChatID)
		if err != nil {
			return err
		}
		allowlisted := false
		var req *store.AdmissionRequest
		if joining && mode == store.AccessModeAllowlist {
			if allowlisted, err = store.AllowlistContains(ctx, tx, obs.ChatID); err != nil {
				return err
			}
			if !allowlisted {
				req, err = store.GetAdmissionRequest(ctx, tx, obs.ChatID)
				if errors.Is(err, store.ErrNotFound) {
					req, err = nil, nil
				}
				if err != nil {
					return err
				}
			}
		}
		res = Transition(cur, mode, allowlisted, req, obs, now)
		if err := s.apply(ctx, tx, cur, res); err != nil {
			return err
		}
		if res.Group == nil || !res.ReplaceAdmins || s.adminsHook == nil {
			return nil
		}
		// The hook must only use tx: SQLite has a single connection, and this transaction holds it,
		// so any other handle would wait forever.
		notices, err = s.adminsHook.AdminsReplaced(ctx, tx, res.Group, res.Admins)
		return err
	})
	if err != nil {
		notices = nil
	}
	return res, notices, err
}

func (s *Service) apply(ctx context.Context, tx *gorm.DB, cur *store.Group, res Result) error {
	if res.Group != nil && res.GroupDirty {
		if cur == nil {
			// Two first sightings of the same group can race on the unique chat_id; the loser retries
			// the whole observation against the row the winner created.
			created := tx.WithContext(ctx).Clauses(onConflictNothing).Create(res.Group)
			if created.Error != nil {
				return created.Error
			}
			if created.RowsAffected == 0 {
				return errInsertRace
			}
		} else if err := tx.WithContext(ctx).Select("*").Omit(writeBackOmit...).Updates(res.Group).Error; err != nil { //nolint:unqueryvet // Select("*") makes Updates write back zero-valued fields too; Omit excludes the columns that must not be written
			return err
		}
	}
	if res.RequestDirty && res.Request != nil {
		if err := store.SaveAdmissionRequest(ctx, tx, res.Request); err != nil {
			return err
		}
	}
	if res.Group == nil {
		return nil
	}
	if res.ReplaceAdmins {
		if err := store.ReplaceGroupAdmins(ctx, tx, res.Group.ID, res.Admins); err != nil {
			return err
		}
	}
	if m := res.Member; m != nil {
		if m.AdminType == "" {
			return store.DeleteGroupAdmin(ctx, tx, res.Group.ID, m.TelegramID)
		}
		return store.UpsertGroupAdmin(ctx, tx, store.GroupAdmin{GroupID: res.Group.ID, TelegramID: m.TelegramID, AdminType: m.AdminType, DisplayName: m.DisplayName})
	}
	return nil
}

// ObserveMigration moves a group from a basic group's chat ID to its supergroup's. Both migration
// messages and a sync that hits the old ID end up here, in any order and any number of times.
func (s *Service) ObserveMigration(ctx context.Context, oldChatID, newChatID int64) error {
	if oldChatID == 0 || newChatID == 0 || oldChatID == newChatID {
		return nil
	}
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		oldG, err := store.LockGroupByChatID(ctx, tx, oldChatID)
		if err != nil {
			return err
		}
		newG, err := store.LockGroupByChatID(ctx, tx, newChatID)
		if err != nil {
			return err
		}
		plan := PlanMigration(oldG, newG)
		if err := store.ReKeyChat(ctx, tx, oldChatID, newChatID); err != nil {
			return err
		}
		if plan.Noop {
			return nil
		}
		if plan.DeleteID != 0 {
			if _, _, err := store.ClearServiceBot(ctx, tx, plan.DeleteID, store.UnboundGroupMerged, s.o.Clock()); err != nil {
				return err
			}
			// 必须在 DeleteGroup 之前、同一个事务里：行删掉以后就没人知道这些导出的文件属于一个已经不在的群
			if err := store.RevokeGroupExports(ctx, tx, plan.DeleteID, s.o.Clock()); err != nil {
				return err
			}
			if err := store.DeleteGroup(ctx, tx, plan.DeleteID); err != nil {
				return err
			}
		}
		oldG.ChatID = newChatID
		oldG.Type = "supergroup"
		oldG.BotStatus = plan.BotStatus
		if err := store.UpdateGroup(ctx, tx, oldG, "ChatID", "Type", "BotStatus"); err != nil {
			return fmt.Errorf("re-key group %d: %w", oldG.ID, err)
		}
		return nil
	})
}

func (s *Service) runEffects(ctx context.Context, chatID int64, effects []Effect) {
	for _, e := range effects {
		switch e {
		case EffectSync:
			if _, err := s.SyncChat(ctx, chatID, SyncOptions{}); err != nil {
				s.o.Log.InfoContext(ctx, "group sync after join failed", "chat_id", chatID, "err", err)
			}
		case EffectLeaveWithNotice:
			s.Enforce(ctx, chatID, true)
		case EffectLeave:
			s.Enforce(ctx, chatID, false)
		}
	}
}
