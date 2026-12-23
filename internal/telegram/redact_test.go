package telegram

import (
	"encoding/json"
	"strings"
	"testing"
)

const redactToken = "7123456789:AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw_"

func TestRedact(t *testing.T) {
	newBot := "Done! Congratulations on your new bot. You will find it at t.me/my_bot.\n\nUse this token to access the HTTP API:\n" + redactToken + "\nKeep your token secure and store it safely."
	tokenOnly := "You can use this token to access HTTP API:\n" + redactToken + "\n\nFor a description of the Bot API, see this page: https://core.telegram.org/bots/api"
	escaped, _ := json.Marshal(map[string]string{"text": newBot})
	for name, in := range map[string]string{"newbot": newBot, "token": tokenOnly, "json": string(escaped)} {
		out := Redact(in)
		if strings.Contains(out, redactToken) || strings.Contains(out, "AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw_") {
			t.Errorf("%s: token left in %q", name, out)
		}
		if strings.Count(out, "***") != 1 {
			t.Errorf("%s: want one ***, got %q", name, out)
		}
	}
	if name := "json"; !json.Valid([]byte(Redact(string(escaped)))) {
		t.Errorf("%s: redacted JSON no longer valid", name)
	}
	plain := "no token here: 12345:short and t.me/my_bot"
	if got := Redact(plain); got != plain {
		t.Errorf("Redact(%q) = %q", plain, got)
	}
}

func TestHasToken(t *testing.T) {
	if !HasToken("x 7123456789:AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw_ y") || HasToken("123456:fake-token") {
		t.Fatal("HasToken")
	}
}
