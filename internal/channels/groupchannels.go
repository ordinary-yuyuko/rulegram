package channels

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/secrets"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type CreateGroupChannelInput struct {
	TemplateID int64
	Name       string
	Key        string
}

type UpdateGroupChannelInput struct {
	Name *string
	Key  *string
}

type GroupPresetView struct {
	ID          int64
	DisplayName string
	ModelID     string
}

type GroupPlatformChannelView struct {
	ID             int64
	Name           string
	Protocol       string
	Usable         bool
	UnusableReason *string
	Models         []GroupPresetView
}

type GroupTemplateView struct {
	ID       int64
	Name     string
	Protocol string
	Host     string
}

type TemplateRef struct {
	ID   int64
	Name string
}

type GroupChannelView struct {
	ID             int64
	Name           string
	Template       TemplateRef
	Protocol       string
	Host           string
	KeyLast4       *string
	Usable         bool
	UnusableReason *string
	CreatedBy      Actor
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type GroupChannelsView struct {
	PlatformChannels  []GroupPlatformChannelView
	Templates         []GroupTemplateView
	GroupChannels     []GroupChannelView
	GroupChannelCount int
	GroupChannelLimit int
	Delegation        bool
}

func reasonPtr(r string) *string {
	if r == "" {
		return nil
	}
	return &r
}

func templateUnavailable() *OpError {
	return &OpError{Reason: ReasonInvalidInput, Fields: []FieldError{{Field: "template_id", Code: CodeTemplateUnavailable}}}
}

func groupChannelErr(err error) error {
	switch {
	case errors.Is(err, store.ErrDuplicate):
		return &OpError{Reason: ReasonNameTaken}
	case errors.Is(err, store.ErrForeignKey):
		return templateUnavailable()
	}
	return err
}

func (s *Service) groupChannelView(ctx context.Context, gc store.GroupChannel) (GroupChannelView, error) {
	names, err := store.GetUserDisplayNames(ctx, s.o.DB, []int64{gc.CreatedBy})
	if err != nil {
		return GroupChannelView{}, err
	}
	return buildGroupChannelView(gc, names), nil
}

func buildGroupChannelView(gc store.GroupChannel, names map[int64]string) GroupChannelView {
	_, usable, reason := ResolveGroup(gc, gc.Template, gc.GroupID)
	by := Actor{TelegramID: gc.CreatedBy}
	if n, ok := names[gc.CreatedBy]; ok {
		by.DisplayName = &n
	}
	return GroupChannelView{
		ID:             gc.ID,
		Name:           gc.Name,
		Template:       TemplateRef{ID: gc.Template.ID, Name: gc.Template.Name},
		Protocol:       gc.Template.Protocol,
		Host:           displayHost(gc.Template.BaseURL),
		KeyLast4:       gc.KeyLast4,
		Usable:         usable,
		UnusableReason: reasonPtr(reason),
		CreatedBy:      by,
		CreatedAt:      gc.CreatedAt,
		UpdatedAt:      gc.UpdatedAt,
	}
}

func (s *Service) CreateGroupChannel(ctx context.Context, by, groupID int64, in CreateGroupChannelInput) (*GroupChannelView, error) {
	var fe []FieldError
	name, code := validName(in.Name)
	if code != "" {
		fe = append(fe, FieldError{Field: "name", Code: code})
	}
	key, code := validKey(in.Key)
	if code != "" {
		fe = append(fe, FieldError{Field: "key", Code: code})
	}
	if len(fe) > 0 {
		return nil, &OpError{Reason: ReasonInvalidInput, Fields: fe}
	}
	var id int64
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Lock the group row first: without it concurrent creates on PostgreSQL all see the
		// same count and overshoot the limit (research R15).
		if _, err := store.LockGroupByID(ctx, tx, groupID); err != nil {
			return err
		}
		tpl, err := store.GetTemplate(ctx, tx, in.TemplateID)
		if errors.Is(err, store.ErrNotFound) || (err == nil && !tpl.Enabled) {
			return templateUnavailable()
		}
		if err != nil {
			return err
		}
		limit, _, _, err := store.GetGroupChannelLimit(ctx, tx)
		if err != nil {
			return err
		}
		n, err := store.CountGroupChannels(ctx, tx, groupID)
		if err != nil {
			return err
		}
		if n >= int64(limit) {
			return &OpError{Reason: ReasonLimitReached, Msg: fmt.Sprintf("group channel limit is %d", limit)}
		}
		now := s.o.Clock()
		gc := store.GroupChannel{
			GroupID: groupID, TemplateID: tpl.ID, Name: name,
			CreatedBy: by, UpdatedBy: by, CreatedAt: now, UpdatedAt: now,
		}
		// Insert a placeholder first and seal afterwards: the ciphertext's owner contains the
		// row id, which only exists after the insert (research R2).
		if err := store.CreateGroupChannel(ctx, tx, &gc); err != nil {
			return err
		}
		ct := s.o.Key.Seal(secrets.GroupChannelOwner(gc.ID), []byte(key))
		id = gc.ID
		return store.SetGroupChannelKey(ctx, tx, gc.ID, ct, secrets.Last4(key))
	})
	if err != nil {
		return nil, groupChannelErr(err)
	}
	return s.getGroupChannelView(ctx, groupID, id)
}

func (s *Service) getGroupChannelView(ctx context.Context, groupID, id int64) (*GroupChannelView, error) {
	gc, err := store.GetGroupChannel(ctx, s.o.DB, groupID, id)
	if err != nil {
		return nil, err
	}
	v, err := s.groupChannelView(ctx, *gc)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func (s *Service) UpdateGroupChannel(ctx context.Context, by, groupID, id int64, in UpdateGroupChannelInput) (*GroupChannelView, error) {
	var fe []FieldError
	var name, key string
	if in.Name != nil {
		var code string
		if name, code = validName(*in.Name); code != "" {
			fe = append(fe, FieldError{Field: "name", Code: code})
		}
	}
	if in.Key != nil {
		var code string
		if key, code = validKey(*in.Key); code != "" {
			fe = append(fe, FieldError{Field: "key", Code: code})
		}
	}
	if len(fe) > 0 {
		return nil, &OpError{Reason: ReasonInvalidInput, Fields: fe}
	}
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		gc, err := store.GetGroupChannel(ctx, tx, groupID, id)
		if err != nil {
			return err
		}
		fields := []string{"updated_by", "updated_at"}
		if in.Name != nil {
			gc.Name = name
			fields = append(fields, "name")
		}
		if in.Key != nil {
			gc.KeyCiphertext = s.o.Key.Seal(secrets.GroupChannelOwner(id), []byte(key))
			gc.KeyLast4 = secrets.Last4(key)
			fields = append(fields, "key_ciphertext", "key_last4")
		}
		gc.UpdatedBy = by
		gc.UpdatedAt = s.o.Clock()
		return store.UpdateGroupChannel(ctx, tx, gc, fields...)
	})
	if err != nil {
		return nil, groupChannelErr(err)
	}
	return s.getGroupChannelView(ctx, groupID, id)
}

func (s *Service) DeleteGroupChannel(ctx context.Context, groupID, id int64) error {
	if _, err := store.GetGroupChannel(ctx, s.o.DB, groupID, id); err != nil {
		return err
	}
	refs, err := s.o.NodeUsage.GroupChannelUsers(ctx, groupID, id)
	if err != nil {
		return err
	}
	if len(refs) > 0 {
		return inUseError(refs)
	}
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return store.DeleteGroupChannel(ctx, tx, groupID, id)
	})
}

func (s *Service) ListForGroup(ctx context.Context, groupID int64) (GroupChannelsView, error) {
	var g store.Group
	if err := s.o.DB.WithContext(ctx).Take(&g, groupID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return GroupChannelsView{}, store.ErrNotFound
		}
		return GroupChannelsView{}, err
	}
	out := GroupChannelsView{
		PlatformChannels: []GroupPlatformChannelView{},
		Templates:        []GroupTemplateView{},
		GroupChannels:    []GroupChannelView{},
		Delegation:       g.ChannelDelegation,
	}
	chans, err := store.ListChannels(ctx, s.o.DB)
	if err != nil {
		return out, err
	}
	for _, c := range chans {
		presets, err := store.ListChannelModels(ctx, s.o.DB, c.ID)
		if err != nil {
			return out, err
		}
		usable, reason := ResolvePlatform(c.Channel, len(presets))
		v := GroupPlatformChannelView{ID: c.ID, Name: c.Name, Protocol: c.Protocol, Usable: usable, UnusableReason: reasonPtr(reason), Models: []GroupPresetView{}}
		for _, p := range presets {
			v.Models = append(v.Models, GroupPresetView{ID: p.ID, DisplayName: p.DisplayName, ModelID: p.ModelID})
		}
		out.PlatformChannels = append(out.PlatformChannels, v)
	}
	tpls, err := store.ListTemplates(ctx, s.o.DB)
	if err != nil {
		return out, err
	}
	for _, t := range tpls {
		if t.Enabled {
			out.Templates = append(out.Templates, GroupTemplateView{ID: t.ID, Name: t.Name, Protocol: t.Protocol, Host: displayHost(t.BaseURL)})
		}
	}
	gcs, err := store.ListGroupChannels(ctx, s.o.DB, groupID)
	if err != nil {
		return out, err
	}
	ids := make([]int64, 0, len(gcs))
	for _, gc := range gcs {
		ids = append(ids, gc.CreatedBy)
	}
	names, err := store.GetUserDisplayNames(ctx, s.o.DB, ids)
	if err != nil {
		return out, err
	}
	for _, gc := range gcs {
		out.GroupChannels = append(out.GroupChannels, buildGroupChannelView(gc, names))
	}
	out.GroupChannelCount = len(gcs)
	if out.GroupChannelLimit, _, _, err = store.GetGroupChannelLimit(ctx, s.o.DB); err != nil {
		return out, err
	}
	return out, nil
}
