package enrich

import (
	"context"
	"encoding/json"
	"time"

	"github.com/madousho-ai/madoumaki/internal/profiles"
)

type ChannelResult struct {
	Status      string
	Source      string
	FetchedAt   time.Time
	ID          int64
	Title       string
	Username    string
	Subscribers *int
	Description *string
	Avatar      *profiles.File
	Post        *profiles.ChannelPost
}

func (x *Session) PersonalChannel(ctx context.Context, user, channel int64) ChannelResult {
	target := profiles.PersonalChannelTarget(user, channel)
	if r, ok := x.channels[target]; ok {
		r.Source = SourceTask
		x.use(profiles.KindPersonalChannel, target, r.Source, r.Status, r.FetchedAt)
		return r
	}
	r := ChannelResult{Status: profiles.StatusFailed, ID: channel}
	if s, ok := x.senders[user]; ok && s.PersonalChat != nil && s.PersonalChat.ID == channel {
		r.Title, r.Username = s.PersonalChat.Title, s.PersonalChat.Username
	}
	if x.o.Profiles == nil {
		return r
	}
	res := x.o.Profiles.Get(ctx, profiles.KindPersonalChannel, x.botID, target)
	r.Status, r.Source, r.FetchedAt = res.Status, SourceFetched, res.FetchedAt.UTC()
	if res.FromCache {
		r.Source = SourceCache
	}
	if res.Status == profiles.StatusOK {
		var v profiles.PersonalChannel
		if err := json.Unmarshal(res.Data, &v); err != nil {
			r.Status = profiles.StatusFailed
		} else {
			r.Subscribers, r.Description, r.Avatar, r.Post = v.Subscribers, v.Description, v.Avatar, v.Post
		}
	}
	x.channels[target] = r
	x.use(profiles.KindPersonalChannel, target, r.Source, r.Status, r.FetchedAt)
	return r
}
