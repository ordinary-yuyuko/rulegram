package enrich

import (
	"context"
	"time"

	"github.com/madousho-ai/madoumaki/internal/imaging"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/profiles"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

type Downloader interface {
	DownloadFile(ctx context.Context, f material.File, limit int64) ([]byte, telegram.FileStatus, error)
}

type Bots interface {
	ForBot(ctx context.Context, botID int64) (Downloader, error)
}

type Pool interface {
	Lookup(ctx context.Context, fileUniqueID string, frames, repair bool) ([]imaging.Image, bool)
	MarkOversize(ctx context.Context, fileUniqueID string) error
}

const (
	SourceFetched = "fetched"
	SourceCache   = "cache"
	SourceTask    = "task"
	SourceSample  = "sample"
	SourcePool    = "pool"
)

type Options struct {
	Profiles   *profiles.Service
	Bots       Bots
	Pages      profiles.PageFetcher
	Pool       Pool
	Budget     Budget
	ImageLimit int64
	Clock      func() time.Time
}

type Service struct{ o Options }

func New(o Options) *Service {
	if o.Budget == (Budget{}) {
		o.Budget = DefaultBudget
	}
	if o.ImageLimit == 0 {
		o.ImageLimit = 4 << 20
	}
	if o.Clock == nil {
		o.Clock = time.Now
	}
	return &Service{o: o}
}

type Use struct {
	Kind      string
	Target    string
	Source    string
	Status    string
	FetchedAt time.Time
}

type Session struct {
	o         Options
	botID     int64
	lookups   *LookupBudget
	downloads *DownloadBudget
	seed      Seed
	senders   map[int64]SenderResult
	refs      map[string]*refEntry
	sets      map[string]*packEntry
	emoji     map[string]*packEntry
	channels  map[string]ChannelResult
	images    map[string][]ImageResult
	uses      []Use
	readOnly  bool
}

type Limit struct {
	Lookups int
	Window  time.Duration
}

func (s *Service) Session(botID int64, l Limit) *Session {
	b := s.o.Budget
	if l.Lookups > 0 {
		b.Lookups = l.Lookups
	}
	if l.Window > 0 {
		b.Window = l.Window
	}
	return &Session{
		o:         s.o,
		botID:     botID,
		lookups:   newLookupBudget(b, s.o.Clock),
		downloads: &DownloadBudget{left: s.o.Budget.Images},
		senders:   map[int64]SenderResult{},
		refs:      map[string]*refEntry{},
		sets:      map[string]*packEntry{},
		emoji:     map[string]*packEntry{},
		channels:  map[string]ChannelResult{},
		images:    map[string][]ImageResult{},
	}
}

func (x *Session) ReadOnly() { x.readOnly = true }

func (x *Session) Lookups() *LookupBudget { return x.lookups }

func (x *Session) Downloads() *DownloadBudget { return x.downloads }

func (x *Session) Uses() []Use { return append([]Use(nil), x.uses...) }

func (x *Session) use(kind profiles.Kind, target, source, status string, at time.Time) {
	x.uses = append(x.uses, Use{Kind: string(kind), Target: target, Source: source, Status: status, FetchedAt: at})
}
