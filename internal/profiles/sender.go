package profiles

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/madousho-ai/madoumaki/internal/telegram"
)

type ProfileGetter interface {
	GetUserProfile(ctx context.Context, id int64) (telegram.Profile, string, error)
}

const SenderVersion = 3

type Sender struct {
	V            int           `json:"v"`
	Bio          *string       `json:"bio,omitempty"`
	Description  *string       `json:"description,omitempty"`
	Avatar       *File         `json:"avatar,omitempty"`
	PersonalChat *PersonalChat `json:"personal_chat,omitempty"`
	EmojiStatus  string        `json:"emoji_status,omitempty"`
}

type File struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
}

type PersonalChat struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Username string `json:"username,omitempty"`
}

type SenderFetcher struct{ Bots Clients[ProfileGetter] }

func (f SenderFetcher) Fetch(ctx context.Context, botID int64, target string) (json.RawMessage, string) {
	id, err := strconv.ParseInt(target, 10, 64)
	if err != nil {
		return nil, StatusNotFound
	}
	tg, err := f.Bots.ForBot(ctx, botID)
	if err != nil {
		return nil, StatusFailed
	}
	p, status, _ := tg.GetUserProfile(ctx, id)
	if status != telegram.ProfileOK {
		return nil, status
	}
	v := Sender{V: SenderVersion}
	if p.Type == "private" {
		v.Bio = &p.Bio
	} else {
		v.Description = &p.Description
	}
	if p.Photo.BigFileID != "" {
		v.Avatar = &File{FileID: p.Photo.BigFileID, FileUniqueID: p.Photo.BigFileUniqueID}
	}
	if p.PersonalChat.ID != 0 {
		v.PersonalChat = &PersonalChat{ID: p.PersonalChat.ID, Title: p.PersonalChat.Title, Username: p.PersonalChat.Username}
	}
	v.EmojiStatus = p.EmojiStatus
	b, err := json.Marshal(v)
	if err != nil {
		return nil, StatusFailed
	}
	return b, StatusOK
}
