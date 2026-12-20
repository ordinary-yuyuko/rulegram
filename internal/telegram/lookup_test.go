package telegram

import (
	"context"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/testutil/faketg"
)

func TestLookupUsername(t *testing.T) {
	fake := faketg.New(t)
	fake.NewGroup(-1001, "Group Title", models.ChatTypeSupergroup)
	fake.AddBotSilently(-1001, 1)
	fake.SetChatDescription(-1001, "group intro")
	fake.SetUsername(-1001, "MyGroup")
	fake.SetUserBio(7, "user bio")
	fake.SetUserName(7, "Ann", "Lee")
	fake.SetUsername(7, "ann")
	fake.SetUserBio(8, "bot bio")
	fake.SetUserName(8, "Helper", "")
	fake.SetUsername(8, "helper_bot")
	fake.SetChatDescription(-100777, "channel intro")
	fake.SetUsername(-100777, "chan")
	fake.SetUsernameAlias("renamed", "ann")
	c := newTestClient(t, fake)
	ctx := context.Background()

	cases := []struct {
		name, status, kind, title, bio string
		id                             int64
	}{
		{"MYGROUP", ProfileOK, ReferenceGroup, "Group Title", "group intro", -1001},
		{"ann", ProfileOK, ReferenceUser, "Ann Lee", "user bio", 7},
		{"helper_bot", ProfileOK, ReferenceBot, "Helper", "bot bio", 8},
		{"chan", ProfileOK, ReferenceChannel, "", "channel intro", -100777},
		{"renamed", ProfileNotFound, "", "", "", 0},
		{"nobody", ProfileNotFound, "", "", "", 0},
	}
	for _, tc := range cases {
		r, status, _ := c.LookupUsername(ctx, tc.name)
		if status != tc.status || r.Kind != tc.kind || r.Name != tc.title || r.Bio != tc.bio || r.ID != tc.id {
			t.Errorf("%s: %+v %s", tc.name, r, status)
		}
	}
	calls := fake.Calls("getChat")
	if calls[0].Params["chat_id"] != "@MYGROUP" {
		t.Errorf("chat_id = %q", calls[0].Params["chat_id"])
	}
	if r, _, _ := c.LookupUsername(ctx, "ann"); r.Username != "ann" {
		t.Errorf("username = %q", r.Username)
	}
}

func TestLookupUsernameZeroID(t *testing.T) {
	fake := faketg.New(t)
	fake.SetUsername(0, "ghost")
	c := newTestClient(t, fake)
	if _, status, _ := c.LookupUsername(context.Background(), "ghost"); status != ProfileNotFound {
		t.Errorf("status = %s", status)
	}
}

func TestLookupUsernameServerError(t *testing.T) {
	fake := faketg.New(t)
	fake.SetUserBio(7, "b")
	fake.SetUsername(7, "ann")
	fake.FailNext("getChat", 0, 1, 500, 0)
	c := newTestClient(t, fake)
	if _, status, err := c.LookupUsername(context.Background(), "ann"); status != ProfileFailed || err == nil {
		t.Errorf("status = %s err = %v", status, err)
	}
}
