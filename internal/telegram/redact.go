package telegram

import "regexp"

var tokenRe = regexp.MustCompile(`[0-9]+:[A-Za-z0-9_-]{30,}`)

func Redact(s string) string { return tokenRe.ReplaceAllString(s, "***") }

func HasToken(s string) bool { return tokenRe.MatchString(s) }
