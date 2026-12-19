package profiles

import (
	"context"
	"errors"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/telegram"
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
		{"user", stubTG{telegram.Profile{ID: 42, Type: "private", Bio: "b"}, telegram.ProfileOK}, `{"bio":"b"}`, StatusOK},
		{"channel", stubTG{telegram.Profile{ID: 42, Type: "channel", Description: "d"}, telegram.ProfileOK}, `{"description":"d"}`, StatusOK},
		{"not found", stubTG{status: telegram.ProfileNotFound}, "", StatusNotFound},
		{"failed", stubTG{status: telegram.ProfileFailed}, "", StatusFailed},
	}
	for _, c := range cases {
		data, st := SenderFetcher{TG: c.tg}.Fetch(ctx, "42")
		if st != c.status || string(data) != c.data {
			t.Errorf("%s: %q %q", c.name, data, st)
		}
	}
}
