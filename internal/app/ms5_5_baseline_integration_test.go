//go:build integration

package app_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
)

const m55GoldenDir = "testdata/ms5_5_baseline"

func m55Decision(id string, upID, presetID int64, y int) map[string]any {
	d := plJevDecision(id, "金钱"+id, upID, presetID, "是否包含金钱相关内容")
	d["position"] = map[string]any{"x": 240, "y": y}
	d["config"].(map[string]any)["blocks"] = []string{"message", "sender", "reply"}
	return d
}

func m55BaselineMessage(chat int64) models.Message {
	text := "进 @somechannel 看看 https://t.me/+AbCd"
	return models.Message{
		ID:   7001,
		Date: 1798000000,
		From: plFrom(plMemberID, "Dee"),
		Text: text,
		Entities: []models.MessageEntity{
			{Type: models.MessageEntityTypeMention, Offset: 2, Length: 12},
			{Type: models.MessageEntityTypeURL, Offset: 18, Length: 18},
		},
		Photo: []models.PhotoSize{
			{FileID: "ph-s", FileUniqueID: "ph-u-s", Width: 90, Height: 60, FileSize: 1200},
			{FileID: "ph-m", FileUniqueID: "ph-u-m", Width: 320, Height: 213, FileSize: 15000},
			{FileID: "ph-l", FileUniqueID: "ph-u-l", Width: 1280, Height: 853, FileSize: 120000},
		},
		ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
			{{Text: "去看看", URL: "https://t.me/otherchannel"}},
		}},
		ReplyToMessage: &models.Message{ID: 7000, Date: 1797999900, From: plFrom(4501, "Eve"), Text: "原消息", Chat: models.Chat{ID: chat, Type: models.ChatTypeSupergroup}},
	}
}

func m55GoldenFile(t *testing.T, name string, got []byte) {
	t.Helper()
	p := filepath.Join(m55GoldenDir, name)
	if os.Getenv("RULEGRAM_UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(m55GoldenDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s differs from golden\ngot:  %s\nwant: %s", name, got, want)
	}
}

func m55Headers(h http.Header) []byte {
	out := map[string][]string{}
	for k, v := range h {
		switch k {
		case "Content-Length", "Accept-Encoding":
			continue
		}
		out[k] = v
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	return append(b, '\n')
}

func TestMS55BaselineBodies(t *testing.T) {
	const chat = int64(-1005501)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	e.TG.SetUserBio(plMemberID, "I like coins")
	oa, oaPreset := e.platform(t, "OpenAI", fakellm.ProtocolOpenAI, e.up.OpenAIURL(), "m-a")
	an, anPreset := e.platform(t, "Anthropic", fakellm.ProtocolAnthropic, e.up.AnthropicURL(), "claude-x")

	src := plSource(false, true, true)
	g := graph2([]any{src,
		m55Decision("dj", e.jev, e.jevPreset, 0),
		m55Decision("do", oa, oaPreset, 160),
		m55Decision("da", an, anPreset, 320),
		plRecord("基线"),
	}, []any{edge("e1", "src", "dj"), edge("e2", "dj", "do"), edge("e3", "do", "da"), edge("e4", "da", "r1")})
	e.only(t, g)

	before := len(e.up.Requests())
	e.push(m55BaselineMessage(chat))
	e.WaitRecords(t, e.gid, 1, plWait)
	e.WaitIdle(t)

	bodies := map[string]fakellm.Request{}
	for _, r := range e.up.Requests()[before:] {
		if r.Method != http.MethodPost {
			continue
		}
		switch {
		case strings.HasPrefix(r.Path, "/jev"):
			bodies["jev"] = r
		case strings.HasPrefix(r.Path, "/openai"):
			bodies["openai"] = r
		case strings.HasPrefix(r.Path, "/anthropic"):
			bodies["anthropic"] = r
		}
	}
	for _, name := range []string{"jev", "openai", "anthropic"} {
		r, ok := bodies[name]
		if !ok {
			t.Fatalf("no %s request; got %d requests", name, len(e.up.Requests())-before)
		}
		m55GoldenFile(t, name+".json", r.Body)
	}
	m55GoldenFile(t, "jev.headers.json", m55Headers(bodies["jev"].Header))
}
