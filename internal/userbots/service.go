package userbots

import (
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/rulegram/internal/groups"
)

type Options struct {
	DB     *gorm.DB
	Groups *groups.Service
	Clock  func() time.Time
}

type Service struct {
	o Options
}

func New(o Options) *Service {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	return &Service{o: o}
}

func (s *Service) now() time.Time { return s.o.Clock().UTC().Truncate(time.Microsecond) }

type ConflictError struct {
	Reason string
}

func (e *ConflictError) Error() string { return "service bot: " + e.Reason }

type InputError struct {
	Field string
	Code  string
}

func (e *InputError) Error() string { return "service bot: invalid " + e.Field }
