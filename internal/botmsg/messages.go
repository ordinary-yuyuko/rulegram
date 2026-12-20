package botmsg

import "strings"

var zh = map[MessageKind]string{
	KindIntro:              "这是 Rulegram 机器人。请在网页上点「用 Telegram 登录」来登录。\n{public_url}",
	KindInvalid:            "登录请求无效或已过期，请回到网页重新发起。",
	KindConfirm:            "有人正在登录 Rulegram 网页后台。\nIP：{ip}\n浏览器：{browser}\n\n如果是你本人，请选择网页上显示的数字。",
	KindInvalidatedOther:   "此登录请求已失效，请回到网页重新发起。",
	KindCancelledByOther:   "登录已取消：这个登录链接被另一个 Telegram 账号打开过。",
	KindContinued:          "已在新消息中继续。",
	KindSuccess:            "✅ 登录成功。请回到发起登录的浏览器，页面会自动进入后台。\n{public_url}",
	KindWrongDigits:        "❌ 数字不匹配，登录已取消。如果不是你发起的登录，可以忽略这条消息。",
	KindNotMe:              "🚫 登录已取消。",
	KindCancelledByRestart: "登录已取消：网页上重新发起了登录。",
	KindExpiredToast:       "已过期",
	KindExpired:            "⌛ 登录请求已过期。",
	KindNotOwner:           "这不是你的登录请求",
	KindNotMeButton:        "不是我",
	KindLoggedOutAll:       "✅ 已退出全部网页会话，所有浏览器都需要重新登录。",
	KindStartCommand:       "关于这个机器人",
	KindLogoutCommand:      "退出全部网页会话",
	KindLeaveNotice:        "此群不在 Bot加群白名单里，bot 将退出。需要使用请联系本实例的 Root。",
	KindNotEligible:        "没有权限：当前实例只允许 Bot加群白名单里的群的群主或群管理员登录。",
	KindEligibilityUnknown: "暂时无法确认你的登录权限，请稍后再点一次。",
	KindDMHeader:           "来自群「{group}」的蓝图「{blueprint}」",
	KindDMAboutDeleted:     "这条消息已删除，48 小时内可在群的「最近操作」里看到",
	KindDMRecordLink:       "执行记录：{url}",
	KindDMMerged:           "另有 {n} 条",
}

var en = map[MessageKind]string{
	KindIntro:              "This is the Rulegram bot. To log in, click \"Log in with Telegram\" on the web page.\n{public_url}",
	KindInvalid:            "This login request is invalid or has expired. Please go back to the web page and start again.",
	KindConfirm:            "Someone is logging in to the Rulegram web admin.\nIP: {ip}\nBrowser: {browser}\n\nIf this is you, choose the number shown on the web page.",
	KindInvalidatedOther:   "This login request is no longer valid. Please go back to the web page and start again.",
	KindCancelledByOther:   "Login cancelled: this login link was opened by another Telegram account.",
	KindContinued:          "Continued in a new message.",
	KindSuccess:            "✅ Logged in. Go back to the browser where you started the login; the page will open the admin panel automatically.\n{public_url}",
	KindWrongDigits:        "❌ The number does not match, login cancelled. If you did not start this login, you can ignore this message.",
	KindNotMe:              "🚫 Login cancelled.",
	KindCancelledByRestart: "Login cancelled: a new login was started on the web page.",
	KindExpiredToast:       "Expired",
	KindExpired:            "⌛ The login request has expired.",
	KindNotOwner:           "This is not your login request",
	KindNotMeButton:        "Not me",
	KindLoggedOutAll:       "✅ Logged out of all web sessions. Every browser will need to log in again.",
	KindStartCommand:       "About this bot",
	KindLogoutCommand:      "Log out of all web sessions",
	KindLeaveNotice:        "This group is not on the bot's group allowlist, so the bot is leaving. Contact the instance Root to request access.",
	KindNotEligible:        "Not allowed: this instance only lets owners and admins of allowlisted groups log in.",
	KindEligibilityUnknown: "Your login permission can't be confirmed right now. Please tap again shortly.",
	KindDMHeader:           "From blueprint \"{blueprint}\" in group \"{group}\"",
	KindDMAboutDeleted:     "This message has been deleted. It is visible for 48 hours under the group's \"Recent actions\".",
	KindDMRecordLink:       "Execution record: {url}",
	KindDMMerged:           "{n} more",
}

func Text(lang string, kind MessageKind, args map[string]string) string {
	table := en
	if strings.HasPrefix(lang, "zh") {
		table = zh
	}
	s := table[kind]
	for k, v := range args {
		s = strings.ReplaceAll(s, "{"+k+"}", v)
	}
	return s
}
