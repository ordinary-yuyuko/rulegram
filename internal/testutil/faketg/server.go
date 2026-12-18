package faketg

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
)

const (
	Token       = "123456:fake-token"
	BotID       = int64(123456)
	BotUsername = "rulegram_test_bot"
)

type Call struct {
	Method string
	Params map[string]string
	At     time.Time
	// MessageID is the id faketg assigned to a sent message, so tests can press its buttons.
	MessageID int
}

type Server struct {
	*httptest.Server

	mu        sync.Mutex
	changed   chan struct{}
	updates   []models.Update
	nextUpd   int64
	nextMsg   int
	calls     []Call
	failGetMe int
}

func New(t testing.TB) *Server {
	s := &Server{changed: make(chan struct{}), nextUpd: 1, nextMsg: 1000}
	s.Server = httptest.NewServer(http.HandlerFunc(s.handle))
	if t != nil {
		t.Cleanup(s.Close)
	}
	return s
}

func (s *Server) URL() string { return s.Server.URL }

func (s *Server) FailGetMe(n int) {
	s.mu.Lock()
	s.failGetMe = n
	s.mu.Unlock()
}

func (s *Server) notifyLocked() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Server) push(u models.Update) {
	s.mu.Lock()
	u.ID = s.nextUpd
	s.nextUpd++
	s.updates = append(s.updates, u)
	s.notifyLocked()
	s.mu.Unlock()
}

func (s *Server) PushMessage(chatType models.ChatType, fromID int64, lang, text string) {
	s.mu.Lock()
	s.nextMsg++
	id := s.nextMsg
	s.mu.Unlock()
	s.push(models.Update{Message: &models.Message{
		ID:   id,
		Date: int(time.Now().Unix()),
		Chat: models.Chat{ID: fromID, Type: chatType},
		From: &models.User{ID: fromID, FirstName: "u" + strconv.FormatInt(fromID, 10), LanguageCode: lang},
		Text: text,
	}})
}

func (s *Server) PushCallback(fromID int64, messageID int, data string) {
	s.mu.Lock()
	cbID := strconv.FormatInt(s.nextUpd, 10)
	s.mu.Unlock()
	s.push(models.Update{CallbackQuery: &models.CallbackQuery{
		ID:   cbID,
		From: models.User{ID: fromID, FirstName: "u" + strconv.FormatInt(fromID, 10)},
		Message: models.MaybeInaccessibleMessage{
			Type:    models.MaybeInaccessibleMessageTypeMessage,
			Message: &models.Message{ID: messageID, Date: int(time.Now().Unix()), Chat: models.Chat{ID: fromID, Type: models.ChatTypePrivate}},
		},
		Data: data,
	}})
}

func (s *Server) Calls(method string) []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Call
	for _, c := range s.calls {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

func (s *Server) WaitFor(method string, n int, timeout time.Duration) []Call {
	deadline := time.After(timeout)
	for {
		s.mu.Lock()
		ch := s.changed
		s.mu.Unlock()
		if got := s.Calls(method); len(got) >= n {
			return got
		}
		select {
		case <-ch:
		case <-deadline:
			return s.Calls(method)
		}
	}
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, "/bot")
	if !ok {
		http.NotFound(w, r)
		return
	}
	token, method, ok := strings.Cut(rest, "/")
	if !ok || token != Token {
		writeErr(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	params := map[string]string{}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		_ = r.ParseMultipartForm(1 << 20)
	} else {
		_ = r.ParseForm()
	}
	for k, v := range r.Form {
		if len(v) > 0 {
			params[k] = v[0]
		}
	}

	s.mu.Lock()
	call := Call{Method: method, Params: params, At: time.Now()}
	if method == "sendMessage" {
		s.nextMsg++
		call.MessageID = s.nextMsg
	}
	s.calls = append(s.calls, call)
	s.notifyLocked()
	fail := method == "getMe" && s.failGetMe > 0
	if fail {
		s.failGetMe--
	}
	s.mu.Unlock()

	switch method {
	case "getMe":
		if fail {
			writeErr(w, http.StatusInternalServerError, "Internal Server Error")
			return
		}
		writeOK(w, models.BotFullInfo{ID: BotID, IsBot: true, FirstName: "Rulegram", Username: BotUsername})
	case "deleteWebhook", "answerCallbackQuery":
		writeOK(w, true)
	case "getUpdates":
		s.getUpdates(w, r, params)
	case "sendMessage":
		id := call.MessageID
		chatID, _ := strconv.ParseInt(params["chat_id"], 10, 64)
		writeOK(w, models.Message{ID: id, Date: int(time.Now().Unix()), Chat: models.Chat{ID: chatID, Type: models.ChatTypePrivate}, Text: params["text"]})
	case "editMessageText":
		id, _ := strconv.Atoi(params["message_id"])
		chatID, _ := strconv.ParseInt(params["chat_id"], 10, 64)
		writeOK(w, models.Message{ID: id, Date: int(time.Now().Unix()), Chat: models.Chat{ID: chatID, Type: models.ChatTypePrivate}, Text: params["text"]})
	default:
		writeErr(w, http.StatusNotFound, "Not Found: method not implemented by faketg")
	}
}

func (s *Server) getUpdates(w http.ResponseWriter, r *http.Request, params map[string]string) {
	offset, _ := strconv.ParseInt(params["offset"], 10, 64)
	timeout, _ := strconv.Atoi(params["timeout"])
	deadline := time.After(time.Duration(timeout) * time.Second)
	for {
		s.mu.Lock()
		var out []models.Update
		kept := s.updates[:0]
		for _, u := range s.updates {
			if u.ID >= offset {
				kept = append(kept, u)
				out = append(out, u)
			}
		}
		s.updates = kept
		ch := s.changed
		s.mu.Unlock()
		if len(out) > 0 || timeout <= 0 {
			if out == nil {
				out = []models.Update{}
			}
			writeOK(w, out)
			return
		}
		select {
		case <-ch:
		case <-deadline:
			writeOK(w, []models.Update{})
			return
		case <-r.Context().Done():
			return
		}
	}
}

func writeOK(w http.ResponseWriter, result any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
}

func writeErr(w http.ResponseWriter, code int, desc string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": code, "description": desc})
}
