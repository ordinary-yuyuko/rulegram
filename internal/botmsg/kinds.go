package botmsg

type MessageKind int

const (
	KindIntro MessageKind = iota
	KindInvalid
	KindConfirm
	KindInvalidatedOther
	KindCancelledByOther
	KindContinued
	KindSuccess
	KindWrongDigits
	KindNotMe
	KindCancelledByRestart
	KindExpiredToast
	KindExpired
	KindNotOwner
	KindNotMeButton
	KindLoggedOutAll
	KindStartCommand
	KindLogoutCommand
	KindLeaveNotice
	KindNotEligible
	KindEligibilityUnknown
)

var AllKinds = []MessageKind{
	KindIntro,
	KindInvalid,
	KindConfirm,
	KindInvalidatedOther,
	KindCancelledByOther,
	KindContinued,
	KindSuccess,
	KindWrongDigits,
	KindNotMe,
	KindCancelledByRestart,
	KindExpiredToast,
	KindExpired,
	KindNotOwner,
	KindNotMeButton,
	KindLoggedOutAll,
	KindStartCommand,
	KindLogoutCommand,
	KindLeaveNotice,
	KindNotEligible,
	KindEligibilityUnknown,
}
