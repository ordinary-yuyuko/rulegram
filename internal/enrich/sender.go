package enrich

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/madousho-ai/madoumaki/internal/profiles"
)

type SenderResult struct {
	Status       string
	Source       string
	FetchedAt    time.Time
	Bio          *string
	Description  *string
	Avatar       *profiles.File
	PersonalChat *profiles.PersonalChat
	EmojiStatus  string
}

func (x *Session) Sender(ctx context.Context, id int64) SenderResult {
	target := strconv.FormatInt(id, 10)
	if r, ok := x.senders[id]; ok {
		r.Source = SourceTask
		x.use(profiles.KindSender, target, r.Source, r.Status, r.FetchedAt)
		return r
	}
	if bio, ok := x.seed.Bios[id]; ok {
		r := SenderResult{Status: profiles.StatusOK, Source: SourceSample, FetchedAt: x.o.Clock().UTC(), Bio: &bio}
		x.senders[id] = r
		x.use(profiles.KindSender, target, r.Source, r.Status, r.FetchedAt)
		return r
	}
	if id == 0 || x.o.Profiles == nil {
		return SenderResult{Status: profiles.StatusFailed}
	}
	res := x.o.Profiles.Get(ctx, profiles.KindSender, x.botID, target)
	r := SenderResult{Status: res.Status, Source: SourceFetched, FetchedAt: res.FetchedAt.UTC()}
	if res.FromCache {
		r.Source = SourceCache
	}
	if res.Status == profiles.StatusOK {
		var v profiles.Sender
		if err := json.Unmarshal(res.Data, &v); err != nil {
			r.Status = profiles.StatusFailed
		} else {
			r.Bio, r.Description, r.Avatar, r.PersonalChat, r.EmojiStatus = v.Bio, v.Description, v.Avatar, v.PersonalChat, v.EmojiStatus
		}
	}
	x.senders[id] = r
	x.use(profiles.KindSender, target, r.Source, r.Status, r.FetchedAt)
	return r
}
