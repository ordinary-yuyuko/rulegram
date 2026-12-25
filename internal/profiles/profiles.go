package profiles

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type Kind string

const (
	KindSender          Kind = "sender"
	KindReference       Kind = "reference"
	KindPublicPage      Kind = "public_page"
	KindPersonalChannel Kind = "personal_channel"
	KindStickerSet      Kind = "sticker_set"
	KindCustomEmoji     Kind = "custom_emoji"
)

const (
	StatusOK       = "ok"
	StatusNotFound = "not_found"
	StatusFailed   = "failed"
)

var defaultTTL = map[Kind]time.Duration{
	KindSender:          1800 * time.Second,
	KindReference:       1800 * time.Second,
	KindPublicPage:      172800 * time.Second,
	KindPersonalChannel: 43200 * time.Second,
	KindStickerSet:      86400 * time.Second,
	KindCustomEmoji:     604800 * time.Second,
}

var maxTTL = map[Kind]time.Duration{
	KindSender:          3600 * time.Second,
	KindReference:       3600 * time.Second,
	KindPublicPage:      604800 * time.Second,
	KindPersonalChannel: 86400 * time.Second,
	KindStickerSet:      604800 * time.Second,
	KindCustomEmoji:     2592000 * time.Second,
}

var allKinds = []Kind{KindSender, KindReference, KindPublicPage, KindPersonalChannel, KindStickerSet, KindCustomEmoji}

var noFailureCache = map[Kind]bool{KindPublicPage: true}

var sharedKey = map[Kind]bool{KindReference: true, KindPublicPage: true, KindStickerSet: true, KindCustomEmoji: true}

var dataVersion = map[Kind]int{KindSender: SenderVersion}

const (
	CodeOutOfRange  = "out_of_range"
	CodeUnknownKind = "unknown_kind"
)

type InvalidInputError struct {
	Kind Kind
	Code string
}

func (e *InvalidInputError) Error() string {
	return fmt.Sprintf("invalid_input: %s: %s", e.Kind, e.Code)
}

type KindInfo struct {
	Kind    Kind
	TTL     time.Duration
	Default time.Duration
	Max     time.Duration
}

type Fetcher interface {
	Fetch(ctx context.Context, botID int64, target string) (data json.RawMessage, status string)
}

type Clients[T any] interface {
	ForBot(ctx context.Context, botID int64) (T, error)
}

type Result struct {
	Data      json.RawMessage
	Status    string
	FromCache bool
	FetchedAt time.Time
}

type Options struct {
	DB           *gorm.DB
	KV           *kv.Store
	Fetchers     map[Kind]Fetcher
	Clock        func() time.Time
	FailureTTL   time.Duration
	FetchTimeout time.Duration
	Log          *slog.Logger
}

type Service struct{ o Options }

func New(o Options) *Service {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.FailureTTL == 0 {
		o.FailureTTL = time.Minute
	}
	if o.FetchTimeout == 0 {
		o.FetchTimeout = 5 * time.Second
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Service{o: o}
}

type entry struct {
	Status    string          `json:"status"`
	FetchedAt time.Time       `json:"fetched_at"`
	Data      json.RawMessage `json:"data"`
}

// TTL is read from instance_settings on every call instead of being cached in the process, so a
// Root shortening it takes effect immediately; Get likewise judges expiry against the current TTL
// rather than the one the entry was written with.
func (s *Service) TTL(ctx context.Context, kind Kind) (time.Duration, error) {
	def := defaultTTL[kind]
	st, err := store.GetSetting(ctx, s.o.DB, store.SettingProfileTTLPrefix+string(kind))
	if err != nil {
		return def, err
	}
	if st == nil {
		return def, nil
	}
	if n, perr := strconv.ParseInt(st.Value, 10, 64); perr == nil && n >= 0 {
		return time.Duration(n) * time.Second, nil
	}
	return def, nil
}

func (s *Service) entryTTL(kind Kind, ttl time.Duration, status string) time.Duration {
	if status != StatusOK && noFailureCache[kind] {
		return 0
	}
	if status != StatusOK && s.o.FailureTTL < ttl {
		return s.o.FailureTTL
	}
	return ttl
}

func (s *Service) Get(ctx context.Context, kind Kind, botID int64, target string) Result {
	r, _ := s.GetGated(ctx, kind, botID, target, nil)
	return r
}

// GetGated: gate is asked only on a cache miss, right before the real fetch, so cached results never
// use up a caller's lookup budget. gate returning false skips the fetch and writes nothing to the cache.
func (s *Service) GetGated(ctx context.Context, kind Kind, botID int64, target string, gate func() (time.Duration, bool)) (Result, bool) {
	f := s.o.Fetchers[kind]
	if f == nil {
		return Result{Status: StatusFailed}, true
	}
	ttl, err := s.TTL(ctx, kind)
	if err != nil {
		s.o.Log.WarnContext(ctx, "profiles: read ttl", "kind", kind, "err", err)
	}
	key, cacheOK := "", false
	if ttl > 0 {
		kb := botID
		if sharedKey[kind] {
			kb = 0
		}
		key, cacheOK = s.cacheKey(ctx, kind, kb, target)
	}
	if cacheOK {
		b, found, err := s.o.KV.GetBytes(ctx, key)
		if err != nil {
			s.o.Log.WarnContext(ctx, "profiles: read cache", "kind", kind, "err", err)
		} else if found {
			var e entry
			if json.Unmarshal(b, &e) == nil && currentVersion(kind, e) && e.FetchedAt.Add(s.entryTTL(kind, ttl, e.Status)).After(s.o.Clock()) {
				return Result{Data: e.Data, Status: e.Status, FromCache: true, FetchedAt: e.FetchedAt}, true
			}
		}
	}

	timeout := s.o.FetchTimeout
	if gate != nil {
		d, ok := gate()
		if !ok {
			return Result{}, false
		}
		timeout = min(timeout, d)
	}
	fctx, cancel := context.WithTimeout(ctx, timeout)
	data, status := f.Fetch(fctx, botID, target)
	cancel()
	now := s.o.Clock().UTC()
	if etl := s.entryTTL(kind, ttl, status); cacheOK && etl > 0 {
		b, err := json.Marshal(entry{Status: status, FetchedAt: now, Data: data})
		if err == nil {
			err = s.o.KV.SetJSON(ctx, key, b, etl)
		}
		if err != nil {
			s.o.Log.WarnContext(ctx, "profiles: write cache", "kind", kind, "err", err)
		}
	}
	return Result{Data: data, Status: status, FetchedAt: now}, true
}

func currentVersion(kind Kind, e entry) bool {
	want := dataVersion[kind]
	if want == 0 || e.Status != StatusOK {
		return true
	}
	var v struct {
		V int `json:"v"`
	}
	return json.Unmarshal(e.Data, &v) == nil && v.V == want
}

func (s *Service) cacheKey(ctx context.Context, kind Kind, botID int64, target string) (string, bool) {
	var gen int64
	b, found, err := s.o.KV.GetBytes(ctx, kv.ProfileGenKey(string(kind)))
	if err != nil {
		s.o.Log.WarnContext(ctx, "profiles: read generation", "kind", kind, "err", err)
		return "", false
	}
	if found {
		if gen, err = strconv.ParseInt(string(b), 10, 64); err != nil {
			return "", false
		}
	}
	return kv.ProfileKey(gen, string(kind), botID, target), true
}

func (s *Service) Kinds(ctx context.Context) ([]KindInfo, error) {
	out := make([]KindInfo, 0, len(allKinds))
	for _, k := range allKinds {
		ttl, err := s.TTL(ctx, k)
		if err != nil {
			return nil, err
		}
		out = append(out, KindInfo{Kind: k, TTL: ttl, Default: defaultTTL[k], Max: maxTTL[k]})
	}
	return out, nil
}

func (s *Service) SetTTL(ctx context.Context, kind Kind, ttl time.Duration, by int64) error {
	limit, ok := maxTTL[kind]
	if !ok {
		return &InvalidInputError{Kind: kind, Code: CodeUnknownKind}
	}
	if ttl < 0 || ttl > limit || ttl%time.Second != 0 {
		return &InvalidInputError{Kind: kind, Code: CodeOutOfRange}
	}
	v := strconv.FormatInt(int64(ttl/time.Second), 10)
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return store.PutSetting(ctx, tx, store.SettingProfileTTLPrefix+string(kind), v, by, s.o.Clock())
	})
}

func (s *Service) Clear(ctx context.Context, kinds ...Kind) error {
	if len(kinds) == 0 {
		kinds = allKinds
	}
	for _, k := range kinds {
		if _, ok := maxTTL[k]; !ok {
			return &InvalidInputError{Kind: k, Code: CodeUnknownKind}
		}
	}
	for _, k := range kinds {
		if err := s.o.KV.Incr(ctx, kv.ProfileGenKey(string(k))); err != nil {
			return err
		}
	}
	return nil
}
