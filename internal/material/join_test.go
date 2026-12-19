package material

import "testing"

func TestJoinMethod(t *testing.T) {
	member := Person{ID: 222, Name: "Bob"}
	admin := Person{ID: 111, Name: "Alice"}
	link := &InviteLink{Name: "春季活动", Creator: admin}
	for _, tc := range []struct {
		name string
		join Join
		want string
	}{
		{"join request approved by admin with invite link", Join{Member: member, Actor: admin, InviteLink: link, ViaJoinRequest: true}, JoinByRequest},
		{"join request by self", Join{Member: member, Actor: member, ViaJoinRequest: true}, JoinByRequest},
		{"invite link", Join{Member: member, Actor: member, InviteLink: link}, JoinByInviteLink},
		{"chat folder invite link", Join{Member: member, Actor: member, ViaChatFolderInviteLink: true}, JoinByInviteLink},
		{"added by admin", Join{Member: member, Actor: admin}, JoinByAdded},
		{"self", Join{Member: member, Actor: member}, JoinBySelf},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := JoinMethod(tc.join); got != tc.want {
				t.Fatalf("JoinMethod = %q, want %q", got, tc.want)
			}
		})
	}
}
