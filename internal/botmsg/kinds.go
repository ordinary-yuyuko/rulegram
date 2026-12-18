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
}
