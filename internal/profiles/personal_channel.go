package profiles

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/madousho-ai/madoumaki/internal/telegram"
)

type ChannelGetter interface {
	PersonalChannelPost(ctx context.Context, user int64) (telegram.ChannelPost, string, error)
	MemberCount(ctx context.Context, chat int64) (int, string, error)
	ChannelInfo(ctx context.Context, chat int64) (telegram.ChannelDetails, string, error)
}

type PersonalChannel struct {
	Subscribers *int         `json:"subscribers,omitempty"`
	Description *string      `json:"description,omitempty"`
	Avatar      *File        `json:"avatar,omitempty"`
	Post        *ChannelPost `json:"post,omitempty"`
}

type ChannelPost struct {
	ID    int         `json:"id"`
	Date  int         `json:"date"`
	Text  string      `json:"text"`
	Photo []PhotoSize `json:"photo,omitempty"`
}

type PhotoSize struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	FileSize     int    `json:"file_size"`
}

func PersonalChannelTarget(user, channel int64) string {
	return strconv.FormatInt(user, 10) + ":" + strconv.FormatInt(channel, 10)
}

type PersonalChannelFetcher struct{ Bots Clients[ChannelGetter] }

func (f PersonalChannelFetcher) Fetch(ctx context.Context, botID int64, target string) (json.RawMessage, string) {
	us, cs, ok := strings.Cut(target, ":")
	user, err1 := strconv.ParseInt(us, 10, 64)
	ch, err2 := strconv.ParseInt(cs, 10, 64)
	if !ok || err1 != nil || err2 != nil {
		return nil, StatusNotFound
	}
	tg, err := f.Bots.ForBot(ctx, botID)
	if err != nil {
		return nil, StatusFailed
	}
	var v PersonalChannel
	got := false
	if p, st, _ := tg.PersonalChannelPost(ctx, user); st == telegram.ProfileOK {
		got = true
		if p.ChatID == ch {
			text := p.Text
			if text == "" {
				text = p.Caption
			}
			post := &ChannelPost{ID: p.ID, Date: p.Date, Text: text}
			for _, s := range p.Photo {
				post.Photo = append(post.Photo, PhotoSize{FileID: s.FileID, FileUniqueID: s.FileUniqueID, Width: s.Width, Height: s.Height, FileSize: s.FileSize})
			}
			v.Post = post
		}
	}
	if n, st, _ := tg.MemberCount(ctx, ch); st == telegram.ProfileOK {
		got = true
		v.Subscribers = &n
	}
	if d, st, _ := tg.ChannelInfo(ctx, ch); st == telegram.ProfileOK {
		got = true
		v.Description = &d.Description
		if d.Photo.BigFileID != "" {
			v.Avatar = &File{FileID: d.Photo.BigFileID, FileUniqueID: d.Photo.BigFileUniqueID}
		}
	}
	if !got {
		return nil, StatusFailed
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, StatusFailed
	}
	return b, StatusOK
}
