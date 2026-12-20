package actions

import (
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/telegram"
)

func TestChooseCall(t *testing.T) {
	cases := []struct {
		name      string
		action    string
		channel   bool
		group     string
		asBan     bool
		call      telegram.Call
		effective string
		reason    string
	}{
		{"kick user supergroup", ActionKick, false, GroupTypeSupergroup, false, telegram.CallRemove, "", ""},
		{"kick user basic group", ActionKick, false, GroupTypeGroup, false, telegram.CallBan, "", ""},
		{"ban user supergroup", ActionBan, false, GroupTypeSupergroup, false, telegram.CallBan, "", ""},
		{"ban user basic group", ActionBan, false, GroupTypeGroup, false, telegram.CallBan, "", ""},
		{"mute user supergroup", ActionMute, false, GroupTypeSupergroup, false, telegram.CallMute, "", ""},
		{"mute user basic group", ActionMute, false, GroupTypeGroup, false, 0, "", telegram.ReasonChatUnsupported},
		{"kick channel supergroup", ActionKick, true, GroupTypeSupergroup, false, telegram.CallBanSenderChat, "", ""},
		{"kick channel basic group", ActionKick, true, GroupTypeGroup, false, telegram.CallBanSenderChat, "", ""},
		{"ban channel supergroup", ActionBan, true, GroupTypeSupergroup, false, telegram.CallBanSenderChat, "", ""},
		{"ban channel basic group", ActionBan, true, GroupTypeGroup, false, telegram.CallBanSenderChat, "", ""},
		{"mute channel setting on", ActionMute, true, GroupTypeSupergroup, true, telegram.CallBanSenderChat, ActionBan, ""},
		{"mute channel setting off", ActionMute, true, GroupTypeSupergroup, false, 0, "", ReasonTargetUnsupported},
		{"delete message", ActionDeleteMessage, false, GroupTypeGroup, false, telegram.CallDelete, "", ""},
		{"delete service message", ActionDeleteServiceMessage, false, GroupTypeSupergroup, false, telegram.CallDelete, "", ""},
		{"delete sent message", ActionDeleteSentMessage, false, GroupTypeSupergroup, false, telegram.CallDelete, "", ""},
		{"approve", ActionApproveJoinRequest, false, GroupTypeSupergroup, false, telegram.CallApprove, "", ""},
		{"decline", ActionDeclineJoinRequest, false, GroupTypeSupergroup, false, telegram.CallDecline, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := chooseCall(c.action, c.channel, c.group, c.asBan)
			if got.Reason != c.reason || got.Effective != c.effective || (c.reason == "" && got.Call != c.call) {
				t.Fatalf("got %+v, want call %v effective %q reason %q", got, c.call, c.effective, c.reason)
			}
		})
	}
}

func TestMuteUntil(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	if got := muteUntil(now, 60); !got.Equal(now.Add(time.Minute)) {
		t.Fatalf("60s: %v", got)
	}
	if got := muteUntil(now, 0); !got.IsZero() {
		t.Fatalf("0s: %v", got)
	}
}
