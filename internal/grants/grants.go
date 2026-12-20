package grants

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type Item string

const (
	References      Item = "references"
	PublicPages     Item = "public_pages"
	Images          Item = "images"
	PersonalChannel Item = "personal_channel"
	ImageStorage    Item = "image_storage"
)

const keyPrefix = "grants."

type Set struct{ References, PublicPages, Images, PersonalChannel, ImageStorage bool }

type Exceptions struct{ References, PublicPages, Images, PersonalChannel, ImageStorage *bool }

type Service struct{ db *gorm.DB }

func New(db *gorm.DB) *Service { return &Service{db: db} }

func key(it Item) string { return keyPrefix + string(it) }

var allKeys = []string{key(References), key(PublicPages), key(Images), key(PersonalChannel), key(ImageStorage)}

func (s *Service) Defaults(ctx context.Context) (Set, error) {
	rows, err := store.GetSettings(ctx, s.db, allKeys...)
	if err != nil {
		return Set{}, err
	}
	on := func(it Item) bool { return rows[key(it)] == "true" }
	return Set{
		References:      on(References),
		PublicPages:     on(PublicPages),
		Images:          on(Images),
		PersonalChannel: on(PersonalChannel),
		ImageStorage:    on(ImageStorage),
	}, nil
}

func (s *Service) SetDefaults(ctx context.Context, set Set, by int64) error {
	now := time.Now().UTC()
	vals := map[Item]bool{
		References:      set.References,
		PublicPages:     set.PublicPages,
		Images:          set.Images,
		PersonalChannel: set.PersonalChannel,
		ImageStorage:    set.ImageStorage,
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for it, v := range vals {
			val := "false"
			if v {
				val = "true"
			}
			if err := store.PutSetting(ctx, tx, key(it), val, by, now); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) For(ctx context.Context, g *store.Group) (Set, error) {
	d, err := s.Defaults(ctx)
	if err != nil {
		return Set{}, err
	}
	return Effective(d, g), nil
}

func (s *Service) SetGroup(ctx context.Context, groupID int64, e Exceptions) (Exceptions, error) {
	res := s.db.WithContext(ctx).Model(&store.Group{}).Where("id = ?", groupID).Updates(map[string]any{
		"grant_references":       e.References,
		"grant_public_pages":     e.PublicPages,
		"grant_images":           e.Images,
		"grant_personal_channel": e.PersonalChannel,
		"grant_image_storage":    e.ImageStorage,
		"updated_at":             time.Now().UTC(),
	})
	if res.Error != nil {
		return Exceptions{}, res.Error
	}
	if res.RowsAffected == 0 {
		return Exceptions{}, store.ErrNotFound
	}
	return e, nil
}

func Effective(defaults Set, g *store.Group) Set {
	pick := func(def bool, exc *bool) bool {
		if exc != nil {
			return *exc
		}
		return def
	}
	return Set{
		References:      pick(defaults.References, g.GrantReferences),
		PublicPages:     pick(defaults.PublicPages, g.GrantPublicPages),
		Images:          pick(defaults.Images, g.GrantImages),
		PersonalChannel: pick(defaults.PersonalChannel, g.GrantPersonalChannel),
		ImageStorage:    pick(defaults.ImageStorage, g.GrantImageStorage),
	}
}

func Custom(g *store.Group) bool {
	return g.GrantReferences != nil || g.GrantPublicPages != nil || g.GrantImages != nil ||
		g.GrantPersonalChannel != nil || g.GrantImageStorage != nil
}

type GroupView struct {
	Exceptions Exceptions
	Defaults   Set
	Effective  Set
	Custom     bool
}

func (s *Service) Group(ctx context.Context, groupID int64) (GroupView, error) {
	g, err := store.GetGroup(ctx, s.db, groupID)
	if err != nil {
		return GroupView{}, err
	}
	d, err := s.Defaults(ctx)
	if err != nil {
		return GroupView{}, err
	}
	return GroupView{
		Exceptions: Exceptions{References: g.GrantReferences, PublicPages: g.GrantPublicPages, Images: g.GrantImages,
			PersonalChannel: g.GrantPersonalChannel, ImageStorage: g.GrantImageStorage},
		Defaults:  d,
		Effective: Effective(d, g),
		Custom:    Custom(g),
	}, nil
}
