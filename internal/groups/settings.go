package groups

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const (
	ServiceJoin            = "join"
	ServiceLeave           = "leave"
	ServicePin             = "pin"
	ServiceChatInfo        = "chat_info"
	ServiceVideoChat       = "video_chat"
	ServiceAutoDeleteTimer = "auto_delete_timer"
)

var ServiceKinds = []string{ServiceJoin, ServiceLeave, ServicePin, ServiceChatInfo, ServiceVideoChat, ServiceAutoDeleteTimer}

var ErrUnknownServiceKind = errors.New("unknown service message kind")

type Settings struct {
	DeleteServiceMessages []string
	MuteChannelAsBan      bool
}

func SettingsOf(g *store.Group) Settings {
	return Settings{DeleteServiceMessages: parseServiceKinds(g.DeleteServiceMessages), MuteChannelAsBan: g.MuteChannelAsBan}
}

func DeletesServiceMessage(g *store.Group, kind string) bool {
	return slices.Contains(parseServiceKinds(g.DeleteServiceMessages), kind)
}

func parseServiceKinds(raw string) []string {
	var kinds []string
	if json.Unmarshal([]byte(raw), &kinds) != nil {
		return []string{}
	}
	out := []string{}
	for _, k := range kinds {
		if slices.Contains(ServiceKinds, k) && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

func (s *Service) Settings(ctx context.Context, groupID int64) (Settings, error) {
	g, err := store.GetGroup(ctx, s.o.DB, groupID)
	if err != nil {
		return Settings{}, err
	}
	return SettingsOf(g), nil
}

func (s *Service) SetSettings(ctx context.Context, groupID int64, in Settings) (Settings, error) {
	kinds := []string{}
	for _, k := range in.DeleteServiceMessages {
		if !slices.Contains(ServiceKinds, k) {
			return Settings{}, ErrUnknownServiceKind
		}
		if !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	raw, err := json.Marshal(kinds)
	if err != nil {
		return Settings{}, err
	}
	if err := store.SetGroupSettings(ctx, s.o.DB, groupID, string(raw), in.MuteChannelAsBan); err != nil {
		return Settings{}, err
	}
	return Settings{DeleteServiceMessages: kinds, MuteChannelAsBan: in.MuteChannelAsBan}, nil
}
