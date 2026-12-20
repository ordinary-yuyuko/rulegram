package actions

import (
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/telegram"
)

type choice struct {
	Call      telegram.Call
	Effective string
	Reason    string
}

func chooseCall(action string, targetIsChannel bool, groupType string, muteChannelAsBan bool) choice {
	supergroup := groupType == GroupTypeSupergroup
	switch action {
	case ActionDeleteMessage, ActionDeleteServiceMessage, ActionDeleteSentMessage:
		return choice{Call: telegram.CallDelete}
	case ActionKick:
		if targetIsChannel {
			return choice{Call: telegram.CallBanSenderChat}
		}
		if supergroup {
			return choice{Call: telegram.CallRemove}
		}
		// In a basic group banChatMember only removes the member. The same call in a supergroup is a
		// permanent ban, so this row must not be copied to supergroups; it is not a typo.
		return choice{Call: telegram.CallBan}
	case ActionBan:
		if targetIsChannel {
			return choice{Call: telegram.CallBanSenderChat}
		}
		return choice{Call: telegram.CallBan}
	case ActionMute:
		if targetIsChannel {
			if muteChannelAsBan {
				return choice{Call: telegram.CallBanSenderChat, Effective: ActionBan}
			}
			return choice{Reason: ReasonTargetUnsupported}
		}
		if !supergroup {
			return choice{Reason: telegram.ReasonChatUnsupported}
		}
		return choice{Call: telegram.CallMute}
	case ActionApproveJoinRequest:
		return choice{Call: telegram.CallApprove}
	case ActionDeclineJoinRequest:
		return choice{Call: telegram.CallDecline}
	case ActionSendMessage:
		return choice{Call: telegram.CallSendGroup}
	case ActionDMAdmins:
		return choice{Call: telegram.CallSendPrivate}
	}
	return choice{Reason: telegram.ReasonOther}
}

func muteUntil(now time.Time, seconds int) time.Time {
	if seconds <= 0 {
		return time.Time{}
	}
	return now.Add(time.Duration(seconds) * time.Second)
}
