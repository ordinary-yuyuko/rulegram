package groupkv

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type Options struct {
	DB     *gorm.DB
	KV     *kv.Store
	Clock  func() time.Time
	Sleep  func(context.Context, time.Duration) error
	Logger *slog.Logger
}

type Service struct {
	o Options

	mu    sync.Mutex
	cache map[int64]cachedEffective
}

func New(o Options) *Service {
	if o.Clock == nil {
		o.Clock = func() time.Time { return time.Now().UTC() }
	}
	if o.Sleep == nil {
		o.Sleep = sleep
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	return &Service{o: o, cache: map[int64]cachedEffective{}}
}

type Request struct {
	GroupID int64
	Cmd     Command
	Args    [][]byte
}

type Status struct {
	Used     int64
	Limit    int
	Full     bool
	Disabled bool
}

const writeTimeout = "5s"

func storageErr(err error) error {
	if _, ok := errors.AsType[*Error](err); ok {
		return err
	}
	return fail(ReasonStorage)
}

func (s *Service) Exec(ctx context.Context, r Request) (Result, error) {
	if err := CheckArgs(r.Cmd, r.Args); err != nil {
		return Result{}, err
	}
	now := s.o.Clock()
	if !r.Cmd.Write {
		k, it, err := load(ctx, dbView{db: s.o.DB, groupID: r.GroupID}, r.Cmd, r.Args)
		if err != nil {
			return Result{}, storageErr(err)
		}
		res, _, _, err := apply(r.Cmd, r.Args, k, it, now)
		return res, err
	}
	var res Result
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			for _, q := range []string{"SET LOCAL lock_timeout = '" + writeTimeout + "'", "SET LOCAL statement_timeout = '" + writeTimeout + "'"} {
				if err := tx.Exec(q).Error; err != nil {
					return err
				}
			}
		}
		// 必须是事务里第一条真的写：先读再写的话，SQLite 上会撞上别的写者，PostgreSQL 上两个事务
		// 都读到旧值，同时到达的两次自增会互相覆盖。
		// 靠的是 READ COMMITTED：后到的事务在计数行的锁上等完以后重新读。换成 REPEATABLE READ
		// 会报序列化失败。
		stats, err := store.TouchGroupKV(ctx, tx, r.GroupID)
		if err != nil {
			return err
		}
		v := dbView{db: tx, groupID: r.GroupID}
		k, it, err := load(ctx, v, r.Cmd, r.Args)
		if err != nil {
			return err
		}
		if k != nil && k.expired(now) {
			if err := store.DeleteGroupKVKey(ctx, tx, r.GroupID, r.Args[0]); err != nil {
				return err
			}
			if err := store.AddGroupKVItems(ctx, tx, r.GroupID, -k.Items); err != nil {
				return err
			}
			stats.Items -= k.Items
			k, it = nil, nil
		}
		out, net, changes, err := apply(r.Cmd, r.Args, k, it, now)
		if err != nil {
			return err
		}
		if net > 0 {
			full, err := s.wouldOverflow(ctx, tx, r.GroupID, stats.Items, net, now)
			if err != nil {
				return err
			}
			if full {
				res = fullResult(r.Cmd)
				return nil
			}
		}
		if err := v.commit(ctx, r.Args[0], changes); err != nil {
			return err
		}
		if err := store.AddGroupKVItems(ctx, tx, r.GroupID, net); err != nil {
			return err
		}
		res = out
		return nil
	})
	if err != nil {
		return Result{}, storageErr(err)
	}
	return res, nil
}

func (s *Service) ExecOverlay(ctx context.Context, o *Overlay, r Request) (Result, error) {
	if err := CheckArgs(r.Cmd, r.Args); err != nil {
		return Result{}, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	now := s.o.Clock()
	v := overlayView{o: o, db: dbView{db: s.o.DB, groupID: r.GroupID}, groupID: r.GroupID}
	k, it, err := load(ctx, v, r.Cmd, r.Args)
	if err != nil {
		return Result{}, storageErr(err)
	}
	res, net, changes, err := apply(r.Cmd, r.Args, k, it, now)
	if err != nil || !r.Cmd.Write {
		return res, err
	}
	if net > 0 {
		st, err := s.Status(ctx, r.GroupID)
		if err != nil {
			return Result{}, storageErr(err)
		}
		if st.Limit != Unlimited && st.Used+o.net(r.GroupID, now)+net > int64(st.Limit) {
			return fullResult(r.Cmd), nil
		}
	}
	var base *keyState
	if o.entry(r.GroupID, r.Args[0]) == nil {
		base = k
	}
	o.record(r.GroupID, r.Args[0], base, changes)
	return res, nil
}

func (s *Service) wouldOverflow(ctx context.Context, tx *gorm.DB, groupID, items, net int64, now time.Time) (bool, error) {
	limit, err := itemLimitIn(ctx, tx, groupID)
	if err != nil {
		return false, err
	}
	if limit == Unlimited || items+net <= int64(limit) {
		return false, nil
	}
	expired, err := store.SumExpiredGroupKV(ctx, tx, groupID, now)
	if err != nil {
		return false, err
	}
	return items-expired+net > int64(limit), nil
}

func itemLimitIn(ctx context.Context, db *gorm.DB, groupID int64) (int, error) {
	e, err := effectiveIn(ctx, db, groupID)
	return e.ItemLimit, err
}

func (s *Service) Status(ctx context.Context, groupID int64) (Status, error) {
	e, err := s.Effective(ctx, groupID)
	if err != nil {
		return Status{}, err
	}
	now := s.o.Clock()
	u, err := store.GroupKVUsage(ctx, s.o.DB, []int64{groupID}, now)
	if err != nil {
		return Status{}, err
	}
	st := Status{Used: u[groupID].Items - u[groupID].Expired, Limit: e.ItemLimit, Disabled: e.Disabled}
	st.Full = e.ItemLimit != Unlimited && st.Used >= int64(e.ItemLimit)
	return st, nil
}
