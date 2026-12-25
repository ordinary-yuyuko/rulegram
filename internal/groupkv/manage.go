package groupkv

import (
	"context"
	"strconv"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	ReasonFull        = "group_kv_full"
	ReasonExists      = "group_kv_exists"
	ReasonRateLimited = "group_kv_rate_limited"
	ReasonUnavailable = "group_kv_unavailable"
)

const (
	OpSetString    = "set_string"
	OpAddMember    = "add_member"
	OpRemoveMember = "remove_member"
	OpSetField     = "set_field"
	OpRemoveField  = "remove_field"
	OpSetExpiry    = "set_expiry"
	OpClearExpiry  = "clear_expiry"
	OpDelete       = "delete"
)

var EditOps = []string{OpSetString, OpAddMember, OpRemoveMember, OpSetField, OpRemoveField, OpSetExpiry, OpClearExpiry, OpDelete}

const (
	codeRequired     = "required"
	codeInvalidChars = "invalid_chars"
	codeTooLarge     = "too_large"
	codeUnknownValue = "unknown_value"

	clearBatch = 1000
	writeLimit = 30
	viewLimit  = 120
	rateWindow = time.Minute
)

type Entry struct {
	Name      string
	Type      string
	Items     int64
	ExpiresAt *time.Time
	Value     *string
}

type Member struct {
	Member string
	Value  *string
}

type Edit struct {
	Op         string
	Name       string
	Value      *string
	Member     *string
	Field      *string
	ExpiresIn  *int64
	KeepExpiry bool
	IfAbsent   bool
}

type InputError struct {
	Fields []FieldError
}

func (e *InputError) Error() string { return "group kv: invalid input" }

func invalid(field, code string) error {
	return &InputError{Fields: []FieldError{{Field: field, Code: code}}}
}

type RateLimitedError struct {
	RetryAfter time.Duration
}

func (e *RateLimitedError) Error() string { return "group kv: " + ReasonRateLimited }

func text(b []byte) string { return string([]rune(string(b))) }

func checkName(name string) error {
	switch checkParam(pKey, []byte(name)) {
	case "":
		return nil
	case ReasonKeyEmpty:
		return invalid("name", codeRequired)
	case ReasonTooLarge:
		return invalid("name", codeTooLarge)
	default:
		return invalid("name", codeInvalidChars)
	}
}

func checkText(field string, v *string) error {
	if v == nil {
		return invalid(field, codeRequired)
	}
	if len(*v) > MaxValueBytes {
		return invalid(field, codeTooLarge)
	}
	return nil
}

func checkExpiry(v *int64) error {
	if v == nil {
		return invalid("expires_in", codeRequired)
	}
	if *v <= 0 || *v > maxExpireSeconds {
		return invalid("expires_in", CodeOutOfRange)
	}
	return nil
}

func entryOf(k *store.GroupKVKey) Entry {
	e := Entry{Name: text(k.Name), Type: k.Type, Items: k.Items}
	if k.ExpiresAt != nil {
		at := k.ExpiresAt.UTC()
		e.ExpiresAt = &at
	}
	return e
}

func (s *Service) liveKey(ctx context.Context, groupID int64, name string) (*store.GroupKVKey, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	k, err := store.GetGroupKVKey(ctx, s.o.DB, groupID, []byte(name))
	if err != nil {
		return nil, err
	}
	if k == nil || (k.ExpiresAt != nil && s.o.Clock().After(*k.ExpiresAt)) {
		return nil, store.ErrNotFound
	}
	return k, nil
}

func (s *Service) List(ctx context.Context, groupID int64, prefix string, offset, limit int) ([]Entry, int64, error) {
	rows, total, err := store.ListGroupKVKeys(ctx, s.o.DB, groupID, []byte(prefix), s.o.Clock(), offset, limit)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Entry, len(rows))
	for i := range rows {
		out[i] = entryOf(&rows[i])
	}
	return out, total, nil
}

func (s *Service) Get(ctx context.Context, groupID int64, name string) (Entry, error) {
	k, err := s.liveKey(ctx, groupID, name)
	if err != nil {
		return Entry{}, err
	}
	e := entryOf(k)
	if k.Type == string(typeString) {
		v := text(k.Value)
		e.Value = &v
	}
	return e, nil
}

func (s *Service) Members(ctx context.Context, groupID int64, name string, offset, limit int) ([]Member, int64, error) {
	k, err := s.liveKey(ctx, groupID, name)
	if err != nil {
		return nil, 0, err
	}
	if k.Type == string(typeString) {
		return nil, 0, fail(ReasonWrongType)
	}
	rows, err := store.ListGroupKVItems(ctx, s.o.DB, groupID, k.Name, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Member, len(rows))
	for i, r := range rows {
		out[i] = Member{Member: text(r.Field)}
		if k.Type == string(typeHash) {
			v := text(r.Value)
			out[i].Value = &v
		}
	}
	return out, k.Items, nil
}

func editCommand(e Edit) (Command, [][]byte, error) {
	known := false
	for _, op := range EditOps {
		known = known || op == e.Op
	}
	if !known {
		return Command{}, nil, invalid("op", codeUnknownValue)
	}
	if err := checkName(e.Name); err != nil {
		return Command{}, nil, err
	}
	name := []byte(e.Name)
	var checks []func() error
	cmd := Command{Write: true}
	switch e.Op {
	case OpSetString:
		checks = append(checks, func() error { return checkText("value", e.Value) })
		if e.ExpiresIn != nil {
			checks = append(checks, func() error { return checkExpiry(e.ExpiresIn) })
		}
		if e.ExpiresIn != nil && e.KeepExpiry {
			checks = append(checks, func() error { return invalid("keep_expiry", CodeOutOfRange) })
		}
		cmd.Name, cmd.NX, cmd.KeepTTL = "SET", e.IfAbsent, e.KeepExpiry
		if e.ExpiresIn != nil {
			cmd.TTL = time.Duration(*e.ExpiresIn) * time.Second
		}
	case OpAddMember, OpRemoveMember:
		checks = append(checks, func() error { return checkText("member", e.Member) })
		cmd.Name = "SADD"
		if e.Op == OpRemoveMember {
			cmd.Name = "SREM"
		}
	case OpSetField:
		checks = append(checks, func() error { return checkText("field", e.Field) }, func() error { return checkText("value", e.Value) })
		cmd.Name = "HSET"
	case OpRemoveField:
		checks = append(checks, func() error { return checkText("field", e.Field) })
		cmd.Name = "HDEL"
	case OpSetExpiry:
		checks = append(checks, func() error { return checkExpiry(e.ExpiresIn) })
		cmd.Name = "EXPIRE"
	case OpClearExpiry:
		cmd.Name = "PERSIST"
	case OpDelete:
		cmd.Name = "DEL"
	}
	for _, c := range checks {
		if err := c(); err != nil {
			return Command{}, nil, err
		}
	}
	var args [][]byte
	switch e.Op {
	case OpSetString:
		args = [][]byte{name, []byte(*e.Value)}
	case OpAddMember, OpRemoveMember:
		args = [][]byte{name, []byte(*e.Member)}
	case OpSetField:
		args = [][]byte{name, []byte(*e.Field), []byte(*e.Value)}
	case OpRemoveField:
		args = [][]byte{name, []byte(*e.Field)}
	case OpSetExpiry:
		args = [][]byte{name, []byte(strconv.FormatInt(*e.ExpiresIn, 10))}
	default:
		args = [][]byte{name}
	}
	return cmd, args, nil
}

func (s *Service) Edit(ctx context.Context, groupID int64, e Edit) (Result, error) {
	cmd, args, err := editCommand(e)
	if err != nil {
		return Result{}, err
	}
	res, err := s.Exec(ctx, Request{GroupID: groupID, Cmd: cmd, Args: args})
	if err != nil {
		return Result{}, err
	}
	if res.Full {
		return Result{}, fail(ReasonFull)
	}
	if cmd.NX && res.Fields["ok"] == false {
		return Result{}, fail(ReasonExists)
	}
	return res, nil
}

func (s *Service) Clear(ctx context.Context, groupID int64) (int64, error) {
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		var n int64
		var more bool
		err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if _, err := store.TouchGroupKV(ctx, tx, groupID); err != nil {
				return err
			}
			var err error
			n, more, err = store.DeleteGroupKVBatch(ctx, tx, groupID, false, time.Time{}, clearBatch)
			if err != nil {
				return err
			}
			return store.AddGroupKVItems(ctx, tx, groupID, -n)
		})
		if err != nil {
			return total, err
		}
		total += n
		if !more {
			return total, nil
		}
	}
}

func (s *Service) allow(ctx context.Context, key string, limit int) error {
	ok, retry, err := s.o.KV.AllowKey(ctx, key, limit, rateWindow)
	if err != nil {
		return fail(ReasonUnavailable)
	}
	if !ok {
		return &RateLimitedError{RetryAfter: retry}
	}
	return nil
}

func (s *Service) AllowWrite(ctx context.Context, groupID int64) error {
	return s.allow(ctx, kv.GroupKVWriteRateKey(groupID), writeLimit)
}

func (s *Service) AllowView(ctx context.Context, groupID int64) error {
	return s.allow(ctx, kv.GroupKVReadRateKey(groupID), viewLimit)
}

type Overview struct {
	Used     int64
	Limit    int
	Busy24h  int64
	Disabled bool
}

func (s *Service) Overviews(ctx context.Context, groupIDs []int64) (map[int64]Overview, error) {
	out := make(map[int64]Overview, len(groupIDs))
	if len(groupIDs) == 0 {
		return out, nil
	}
	var gs []store.Group
	if err := s.o.DB.WithContext(ctx).Select("id", "kv_item_limit", "kv_disabled").Where("id IN ?", groupIDs).Find(&gs).Error; err != nil {
		return nil, err
	}
	def, err := s.Defaults(ctx)
	if err != nil {
		return nil, err
	}
	usage, err := store.GroupKVUsage(ctx, s.o.DB, groupIDs, s.o.Clock())
	if err != nil {
		return nil, err
	}
	busy, err := s.BusyCounts(ctx, groupIDs)
	if err != nil {
		s.o.Logger.WarnContext(ctx, "group kv busy counts unavailable", "err", err)
		busy = nil
	}
	for _, g := range gs {
		o := Overview{Limit: def.ItemLimit, Disabled: g.KVDisabled, Busy24h: busy[g.ID]}
		if g.KVItemLimit != nil {
			o.Limit = *g.KVItemLimit
		}
		u := usage[g.ID]
		o.Used = u.Items - u.Expired
		out[g.ID] = o
	}
	return out, nil
}
