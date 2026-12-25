//go:build integration

package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/config"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/testutil"
	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
)

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func newTestClock() *testClock { return &testClock{t: time.Now().UTC()} }

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// wrappedTG sits between the groups service and faketg: it can hold getChatAdministrators for a
// chat until released, and append admins faketg cannot model (other bots).
type wrappedTG struct {
	groups.Telegram

	mu      sync.Mutex
	gates   map[int64]chan struct{}
	entered chan int64
	extra   map[int64][]telegram.ChatMember
}

func (w *wrappedTG) GetChatAdministrators(ctx context.Context, chatID int64) ([]telegram.ChatMember, error) {
	w.mu.Lock()
	gate := w.gates[chatID]
	extra := w.extra[chatID]
	w.mu.Unlock()
	if gate != nil {
		select {
		case w.entered <- chatID:
		default:
		}
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	list, err := w.Telegram.GetChatAdministrators(ctx, chatID)
	if err == nil {
		list = append(list, extra...)
	}
	return list, err
}

func (w *wrappedTG) Hold(chatID int64) (release func()) {
	ch := make(chan struct{})
	w.mu.Lock()
	w.gates[chatID] = ch
	w.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			w.mu.Lock()
			delete(w.gates, chatID)
			w.mu.Unlock()
			close(ch)
		})
	}
}

func (w *wrappedTG) AddExtraAdmin(chatID int64, m telegram.ChatMember) {
	w.mu.Lock()
	w.extra[chatID] = append(w.extra[chatID], m)
	w.mu.Unlock()
}

type groupsEnv struct {
	*testutil.AppEnv

	Clock *testClock
	Wrap  *wrappedTG
}

type groupsAppOpts struct {
	Configure func(*config.Config)
	Tune      func(*groups.Options)
}

// startGroupsApp starts the app with an injectable clock for database times and parks the background
// sweep, so only explicit SweepOnce calls sync groups behind the test's back.
func startGroupsApp(t *testing.T, o groupsAppOpts) *groupsEnv {
	t.Helper()
	ge := &groupsEnv{
		Clock: newTestClock(),
		Wrap:  &wrappedTG{gates: map[int64]chan struct{}{}, entered: make(chan int64, 16), extra: map[int64][]telegram.ChatMember{}},
	}
	ge.AppEnv = testutil.StartApp(t, testutil.AppOptions{
		Configure: func(c *config.Config) {
			c.Groups.AdminSweepInterval = time.Hour
			if o.Configure != nil {
				o.Configure(c)
			}
		},
		TuneGroups: func(g *groups.Options) {
			g.Clock = ge.Clock.Now
			ge.Wrap.Telegram = g.TG
			g.TG = ge.Wrap
			if o.Tune != nil {
				o.Tune(g)
			}
		},
	})
	return ge
}

// callJSON sends body as JSON (nil for none) and returns the status and response body.
func callJSON(t *testing.T, c *http.Client, method, u string, body any) (int, []byte) {
	t.Helper()
	return callJSONCtx(t, context.Background(), c, method, u, body)
}

func callJSONCtx(t *testing.T, ctx context.Context, c *http.Client, method, u string, body any) (int, []byte) {
	t.Helper()
	code, out, err := tryJSON(ctx, c, method, u, body)
	if err != nil {
		t.Fatalf("%s %s: %v", method, u, err)
	}
	return code, out
}

func tryJSON(ctx context.Context, c *http.Client, method, u string, body any) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	return resp.StatusCode, out, err
}

func wantStatus(t *testing.T, what string, got int, body []byte, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: status %d, want %d; body %s", what, got, want, body)
	}
}

type addedByJSON struct {
	TelegramID  int64  `json:"telegram_id"`
	DisplayName string `json:"display_name"`
}

type rootGroupJSON struct {
	ID        int64        `json:"id"`
	ChatID    int64        `json:"chat_id"`
	Title     string       `json:"title"`
	Type      string       `json:"type"`
	BotStatus string       `json:"bot_status"`
	Serving   bool         `json:"serving"`
	AddedBy   *addedByJSON `json:"added_by"`
	JoinedAt  time.Time    `json:"joined_at"`
	LeftAt    *time.Time   `json:"left_at"`
	KV        *struct {
		Used     int64 `json:"used"`
		Limit    int   `json:"limit"`
		Busy24h  int64 `json:"busy_24h"`
		Disabled bool  `json:"disabled"`
	} `json:"kv"`
}

type rootGroupPage struct {
	Items      []rootGroupJSON `json:"items"`
	NextCursor *string         `json:"next_cursor"`
}

func listAllGroupsPage(t *testing.T, env *testutil.AppEnv, c *http.Client, q url.Values) rootGroupPage {
	t.Helper()
	code, body := callJSON(t, c, http.MethodGet, env.BaseURL+"/api/root/groups?"+q.Encode(), nil)
	wantStatus(t, "listAllGroups", code, body, http.StatusOK)
	var p rootGroupPage
	mustJSON(t, body, &p)
	return p
}

// listAllGroups follows next_cursor to the end.
func listAllGroups(t *testing.T, env *testutil.AppEnv, c *http.Client, q url.Values) []rootGroupJSON {
	t.Helper()
	if q == nil {
		q = url.Values{}
	}
	var out []rootGroupJSON
	for range 100 {
		p := listAllGroupsPage(t, env, c, q)
		out = append(out, p.Items...)
		if p.NextCursor == nil {
			return out
		}
		q.Set("cursor", *p.NextCursor)
	}
	t.Fatal("listAllGroups: cursor never ended")
	return nil
}

func findRootGroup(list []rootGroupJSON, chatID int64) *rootGroupJSON {
	for i := range list {
		if list[i].ChatID == chatID {
			return &list[i]
		}
	}
	return nil
}

type groupAdminJSON struct {
	TelegramID  int64  `json:"telegram_id"`
	DisplayName string `json:"display_name"`
	AdminType   string `json:"admin_type"`
}

type groupJSON struct {
	rootGroupJSON

	AdminsSyncedAt *time.Time       `json:"admins_synced_at"`
	AdminsStale    bool             `json:"admins_stale"`
	AdminType      *string          `json:"admin_type"`
	AllowedActions []string         `json:"allowed_actions"`
	Admins         []groupAdminJSON `json:"admins"`
}

type refreshJSON struct {
	Result            string    `json:"result"`
	RetryAfterSeconds int       `json:"retry_after_seconds"`
	Group             groupJSON `json:"group"`
}

type myGroupJSON struct {
	ID        int64  `json:"id"`
	ChatID    int64  `json:"chat_id"`
	Title     string `json:"title"`
	Type      string `json:"type"`
	AdminType string `json:"admin_type"`
	Serving   bool   `json:"serving"`
	BotStatus string `json:"bot_status"`
}

func getGroup(t *testing.T, env *testutil.AppEnv, c *http.Client, id int64) (int, groupJSON, []byte) {
	t.Helper()
	code, body := callJSON(t, c, http.MethodGet, env.BaseURL+"/api/groups/"+strconv.FormatInt(id, 10), nil)
	var g groupJSON
	if code == http.StatusOK {
		mustJSON(t, body, &g)
	}
	return code, g, body
}

func refreshGroup(t *testing.T, env *testutil.AppEnv, c *http.Client, id int64) (int, refreshJSON, []byte) {
	t.Helper()
	code, body := callJSON(t, c, http.MethodPost, env.BaseURL+"/api/groups/"+strconv.FormatInt(id, 10)+"/refresh", nil)
	var r refreshJSON
	if code == http.StatusOK {
		mustJSON(t, body, &r)
	}
	return code, r, body
}

func myGroups(t *testing.T, env *testutil.AppEnv, c *http.Client) []myGroupJSON {
	t.Helper()
	code, body := callJSON(t, c, http.MethodGet, env.BaseURL+"/api/groups", nil)
	wantStatus(t, "listMyGroups", code, body, http.StatusOK)
	var out struct {
		Items []myGroupJSON `json:"items"`
	}
	mustJSON(t, body, &out)
	return out.Items
}

func findMyGroup(list []myGroupJSON, id int64) *myGroupJSON {
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}

// dbGroup returns the registration for chatID, or nil when the group is not registered.
func dbGroup(t *testing.T, env *testutil.AppEnv, chatID int64) *store.Group {
	t.Helper()
	var g store.Group
	err := env.DB.Where("chat_id = ?", chatID).Take(&g).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		t.Fatalf("load group %d: %v", chatID, err)
	}
	return &g
}

func countRows(t *testing.T, env *testutil.AppEnv, model any, where string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := env.DB.Model(model).Where(where, args...).Count(&n).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

// eventually polls cond until it holds; group updates are processed asynchronously.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func chatCalls(env *testutil.AppEnv, method string, chatID int64) []faketg.Call {
	var out []faketg.Call
	id := strconv.FormatInt(chatID, 10)
	for _, c := range env.TG.Calls(method) {
		if c.Params["chat_id"] == id {
			out = append(out, c)
		}
	}
	return out
}

func waitChatCalls(t *testing.T, env *testutil.AppEnv, method string, chatID int64, n int) []faketg.Call {
	t.Helper()
	var got []faketg.Call
	eventually(t, fmt.Sprintf("%d %s calls for chat %d", n, method, chatID), func() bool {
		got = chatCalls(env, method, chatID)
		return len(got) >= n
	})
	return got
}

// stayQuiet fails if method gets more than n calls for chatID within quietWindow.
func stayQuiet(t *testing.T, env *testutil.AppEnv, method string, chatID int64, n int) {
	t.Helper()
	deadline := time.Now().Add(quietWindow)
	for {
		if got := chatCalls(env, method, chatID); len(got) > n {
			t.Fatalf("chat %d: %d %s calls, want %d", chatID, len(got), method, n)
		}
		left := time.Until(deadline)
		if left <= 0 {
			return
		}
		env.TG.WaitFor(method, len(env.TG.Calls(method))+1, left)
	}
}

// waitRegistered waits until the group is registered with the bot present and its admin list synced, and
// makes a never-chosen group use the instance bot, granted, so it is served in either access mode.
func waitRegistered(t *testing.T, env *testutil.AppEnv, chatID int64) *store.Group {
	t.Helper()
	var g *store.Group
	eventually(t, fmt.Sprintf("group %d registered and synced", chatID), func() bool {
		g = dbGroup(t, env, chatID)
		return g != nil && g.BotStatus == store.BotStatusPresent && g.AdminsSyncedAt != nil
	})
	if err := env.DB.Table("groups").Where("id = ? AND service_bot_kind = ?", g.ID, "").
		UpdateColumns(map[string]any{"service_bot_kind": "instance", "instance_bot_grant": true}).Error; err != nil {
		t.Fatal(err)
	}
	return dbGroup(t, env, chatID)
}

func waitBotStatus(t *testing.T, env *testutil.AppEnv, chatID int64, status string) *store.Group {
	t.Helper()
	var g *store.Group
	eventually(t, fmt.Sprintf("group %d bot_status=%s", chatID, status), func() bool {
		g = dbGroup(t, env, chatID)
		return g != nil && g.BotStatus == status
	})
	return g
}

// newGroupWithAdmins creates a faketg group whose owner and admins are already set, before the bot joins.
func newGroupWithAdmins(env *testutil.AppEnv, chatID int64, title string, typ models.ChatType, owner int64, admins ...int64) {
	env.TG.NewGroup(chatID, title, typ)
	if owner != 0 {
		env.TG.AddMemberSilently(chatID, owner, models.ChatMemberTypeOwner)
	}
	for _, a := range admins {
		env.TG.AddMemberSilently(chatID, a, models.ChatMemberTypeAdministrator)
	}
}

func browserFor(t *testing.T, env *testutil.AppEnv, tgID int64) *http.Client {
	t.Helper()
	c := env.NewBrowser()
	login(t, env, c, tgID)
	return c
}

func chatPath(chatID int64) string { return strconv.FormatInt(chatID, 10) }
