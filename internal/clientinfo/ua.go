package clientinfo

import (
	"strings"
	"unicode/utf8"
)

const MaxUserAgentBytes = 512

func TruncateUserAgent(ua string) string {
	if len(ua) <= MaxUserAgentBytes {
		return ua
	}
	cut := MaxUserAgentBytes
	for cut > 0 && !utf8.RuneStart(ua[cut]) {
		cut--
	}
	return ua[:cut]
}

func Summarize(ua string) string {
	return browser(ua) + " · " + system(ua)
}

// 顺序不能调整：Edge、Opera 的 UA 都含 Chrome，Chrome 的 UA 又含 Safari。
func browser(ua string) string {
	switch {
	case strings.Contains(ua, "Telegram"):
		return "Telegram"
	case containsAny(ua, "Edg/", "EdgA/", "EdgiOS/", "Edge/"):
		return "Edge"
	case containsAny(ua, "OPR/", "OPT/", "Opera"):
		return "Opera"
	case containsAny(ua, "Firefox/", "FxiOS/"):
		return "Firefox"
	case containsAny(ua, "Chrome/", "CriOS/", "Chromium/"):
		return "Chrome"
	case strings.Contains(ua, "Safari/"):
		return "Safari"
	}
	return "Other"
}

// iOS、Android 必须先于 macOS、Linux：iPad 的 UA 含 "Mac OS X"，Android 的含 "Linux"。
func system(ua string) string {
	switch {
	case containsAny(ua, "iPhone", "iPad", "iPod"):
		return "iOS"
	case strings.Contains(ua, "Android"):
		return "Android"
	case strings.Contains(ua, "Windows"):
		return "Windows"
	case containsAny(ua, "Macintosh", "Mac OS X"):
		return "macOS"
	case strings.Contains(ua, "Linux"):
		return "Linux"
	}
	return "Other"
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
