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
	Method    string
	Params    map[string]string
	At        time.Time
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
	privacy   bool
	groups    map[int64]*Group
	bios      map[int64]string
	channels  map[int64]string
	avatars   map[int64]models.ChatPhoto
	personal  map[int64]models.Chat
	usernames map[int64]string
	names     map[int64][2]string
	aliases   map[string]string
	fails     []*failRule
	dm        map[int64]DMState
	sent      map[int64][]SentMessage
	files     map[string]*fakeFile
	posts     map[int64][]models.Message
	counts    map[int64]int
}

func New(t testing.TB) *Server {
	s := &Server{changed: make(chan struct{}), nextUpd: 1, nextMsg: 1000, groups: map[int64]*Group{}, bios: map[int64]string{}, channels: map[int64]string{}, avatars: map[int64]models.ChatPhoto{}, personal: map[int64]models.Chat{}, usernames: map[int64]string{}, names: map[int64][2]string{}, aliases: map[string]string{}, dm: map[int64]DMState{}, sent: map[int64][]SentMessage{}, posts: map[int64][]models.Message{}, counts: map[int64]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.handle))
	if t != nil {
		t.Cleanup(s.Close)
	}
	return s
}

func (s *Server) URL() string { return s.Server.URL }

func (s *Server) SetPrivacyMode(on bool) {
	s.mu.Lock()
	s.privacy = on
	s.mu.Unlock()
}

func (s *Server) FailGetMe(n int) {
	s.mu.Lock()
	s.failGetMe = n
	s.mu.Unlock()
}

func (s *Server) notifyLocked() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Server) withLock(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn()
}

func (s *Server) push(u models.Update) { s.withLock(func() { s.pushLocked(u) }) }

func (s *Server) pushLocked(u models.Update) {
	u.ID = s.nextUpd
	s.nextUpd++
	s.updates = append(s.updates, u)
	s.notifyLocked()
}

func (s *Server) AllowedUpdates() []string {
	calls := s.Calls("getUpdates")
	if len(calls) == 0 {
		return nil
	}
	raw := calls[len(calls)-1].Params["allowed_updates"]
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil && raw != "" {
		out = strings.Split(raw, ",")
	}
	return out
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

func (s *Server) Calls(method string, chatID ...int64) []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Call
	for _, c := range s.calls {
		if c.Method == method && (len(chatID) == 0 || c.Params["chat_id"] == strconv.FormatInt(chatID[0], 10)) {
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
	if rest, ok := strings.CutPrefix(r.URL.Path, "/file/bot"); ok {
		s.serveFile(w, r, rest)
		return
	}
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
	privacy := s.privacy
	fail := method == "getMe" && s.failGetMe > 0
	if fail {
		s.failGetMe--
	}
	if name, ok := strings.CutPrefix(params["chat_id"], "@"); ok {
		id, found := s.lookupUsernameLocked(name)
		if !found {
			s.mu.Unlock()
			chatNotFound(w)
			return
		}
		resolved := make(map[string]string, len(params))
		for k, v := range params {
			resolved[k] = v
		}
		resolved["chat_id"] = strconv.FormatInt(id, 10)
		params = resolved
	}
	chatID, _ := strconv.ParseInt(params["chat_id"], 10, 64)
	if method == "getUserPersonalChatMessages" {
		chatID, _ = strconv.ParseInt(params["user_id"], 10, 64)
	}
	if f := s.takeFailLocked(method, chatID); f != nil {
		s.mu.Unlock()
		writeFail(w, f)
		return
	}
	if s.handleGroupLocked(w, method, params, call.MessageID) || s.handleChannelLocked(w, method, params) || s.handleActionLocked(w, method, params) || s.handleFileLocked(w, method, params) {
		s.mu.Unlock()
		return
	}
	if method == "sendMessage" && s.handlePrivateSendLocked(w, chatID, params, call.MessageID) {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

	switch method {
	case "getMe":
		if fail {
			writeErr(w, http.StatusInternalServerError, "Internal Server Error")
			return
		}
		writeOK(w, models.BotFullInfo{ID: BotID, IsBot: true, FirstName: "Rulegram", Username: BotUsername, CanReadAllGroupMessages: !privacy})
	case "deleteWebhook", "answerCallbackQuery", "setMyCommands":
		writeOK(w, true)
	case "getUpdates":
		s.getUpdates(w, r, params)
	case "sendMessage":
		id := call.MessageID
		writeOK(w, models.Message{ID: id, Date: int(time.Now().Unix()), Chat: models.Chat{ID: chatID, Type: models.ChatTypePrivate}, Text: params["text"]})
	case "editMessageText":
		id, _ := strconv.Atoi(params["message_id"])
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

func writeErr(w http.ResponseWriter, code int, desc string) { writeErrParams(w, code, desc, nil) }

func writeErrParams(w http.ResponseWriter, code int, desc string, params map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	body := map[string]any{"ok": false, "error_code": code, "description": desc}
	if params != nil {
		body["parameters"] = params
	}
	_ = json.NewEncoder(w).Encode(body)
}
