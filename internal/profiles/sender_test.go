package profiles

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/telegram"
)

type stubTG struct {
	p      telegram.Profile
	status string
}

func (s stubTG) GetUserProfile(ctx context.Context, id int64) (telegram.Profile, string, error) {
	if s.status != telegram.ProfileOK {
		return telegram.Profile{}, s.status, errors.New("x")
	}
	return s.p, s.status, nil
}

func TestSenderFetcher(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		tg     stubTG
		data   string
		status string
	}{
		{"user", stubTG{telegram.Profile{ID: 42, Type: "private", Bio: "b"}, telegram.ProfileOK}, `{"v":3,"bio":"b"}`, StatusOK},
		{"empty bio", stubTG{telegram.Profile{ID: 42, Type: "private"}, telegram.ProfileOK}, `{"v":3,"bio":""}`, StatusOK},
		{"channel", stubTG{telegram.Profile{ID: 42, Type: "channel", Description: "d"}, telegram.ProfileOK}, `{"v":3,"description":"d"}`, StatusOK},
		{"avatar and personal chat", stubTG{telegram.Profile{ID: 42, Type: "private", Bio: "b",
			Photo:        telegram.ProfilePhoto{BigFileID: "f", BigFileUniqueID: "u"},
			PersonalChat: telegram.PersonalChat{ID: -1007, Title: "t", Username: "n"}}, telegram.ProfileOK},
			`{"v":3,"bio":"b","avatar":{"file_id":"f","file_unique_id":"u"},"personal_chat":{"id":-1007,"title":"t","username":"n"}}`, StatusOK},
		{"emoji status", stubTG{telegram.Profile{ID: 42, Type: "private", Bio: "b", EmojiStatus: "s1"}, telegram.ProfileOK}, `{"v":3,"bio":"b","emoji_status":"s1"}`, StatusOK},
		{"not found", stubTG{status: telegram.ProfileNotFound}, "", StatusNotFound},
		{"failed", stubTG{status: telegram.ProfileFailed}, "", StatusFailed},
	}
	for _, c := range cases {
		data, st := SenderFetcher{Bots: only[ProfileGetter](c.tg)}.Fetch(ctx, testBot, "42")
		if st != c.status || string(data) != c.data {
			t.Errorf("%s: %q %q", c.name, data, st)
		}
	}
}

func TestSenderRoundTrip(t *testing.T) {
	tg := stubTG{telegram.Profile{ID: 42, Type: "private", Bio: "b",
		Photo:        telegram.ProfilePhoto{BigFileID: "f", BigFileUniqueID: "u"},
		PersonalChat: telegram.PersonalChat{ID: -1007, Title: "t", Username: "n"}}, telegram.ProfileOK}
	e := newEnv(t)
	e.s.o.Fetchers[KindSender] = SenderFetcher{Bots: only[ProfileGetter](tg)}
	ctx := context.Background()
	e.s.Get(ctx, KindSender, 7001, "42")
	r := e.s.Get(ctx, KindSender, 7001, "42")
	if !r.FromCache {
		t.Fatal("expected cache hit")
	}
	var v Sender
	if err := json.Unmarshal(r.Data, &v); err != nil {
		t.Fatal(err)
	}
	if v.V != 3 || v.Bio == nil || *v.Bio != "b" || v.Description != nil ||
		v.Avatar == nil || *v.Avatar != (File{FileID: "f", FileUniqueID: "u"}) ||
		v.PersonalChat == nil || *v.PersonalChat != (PersonalChat{ID: -1007, Title: "t", Username: "n"}) {
		t.Fatalf("round trip = %+v", v)
	}
}
