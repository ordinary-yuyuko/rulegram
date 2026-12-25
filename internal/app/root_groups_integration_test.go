//go:build integration

package app_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/store"
)

func TestRootAllGroups(t *testing.T) {
	env := startGroupsApp(t, groupsAppOpts{})
	root := browserFor(t, env.AppEnv, rootID)

	now := time.Now().UTC().Truncate(time.Second)
	granted := true
	var rows []store.Group
	for i := range 120 {
		g := store.Group{
			ChatID:    -1003000000 - int64(i),
			Title:     fmt.Sprintf("Bulk group %03d", i),
			Type:      "supergroup",
			BotStatus: store.BotStatusPresent,
			JoinedAt:  now,

			ServiceBotKind:   store.ServiceBotKindInstance,
			InstanceBotGrant: &granted,
		}
		if i%3 == 0 {
			g.BotStatus = store.BotStatusLeft
			left := now
			g.LeftAt = &left
		}
		switch i {
		case 7:
			g.Title = "CamelCase Club"
		case 8:
			g.Title = "100%_off"
		case 9:
			g.Title = "100 percent off"
		}
		rows = append(rows, g)
	}
	if err := env.DB.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}

	t.Run("分页：limit=50 翻三页不重不漏", func(t *testing.T) {
		q := url.Values{"limit": {"50"}}
		seen := map[int64]bool{}
		var sizes []int
		last := int64(1 << 62)
		for page := 0; ; page++ {
			if page > 3 {
				t.Fatal("more than three pages")
			}
			p := listAllGroupsPage(t, env.AppEnv, root, q)
			sizes = append(sizes, len(p.Items))
			for _, it := range p.Items {
				if seen[it.ID] {
					t.Fatalf("id %d on two pages", it.ID)
				}
				if it.ID >= last {
					t.Fatalf("id %d after %d: not newest first", it.ID, last)
				}
				seen[it.ID], last = true, it.ID
			}
			if p.NextCursor == nil {
				break
			}
			q.Set("cursor", *p.NextCursor)
		}
		for _, it := range listAllGroups(t, env.AppEnv, root, nil) {
			if it.KV == nil || it.KV.Used != 0 || it.KV.Limit != 2000 || it.KV.Busy24h != 0 || it.KV.Disabled {
				t.Fatalf("kv of %d = %+v", it.ID, it.KV)
			}
		}
		if len(seen) != 120 || fmt.Sprint(sizes) != "[50 50 20]" {
			t.Fatalf("pages %v, %d distinct groups", sizes, len(seen))
		}
	})

	t.Run("按群名片段搜索不分大小写，% 和 _ 按字面匹配", func(t *testing.T) {
		got := listAllGroups(t, env.AppEnv, root, url.Values{"q": {"camelcase"}})
		if len(got) != 1 || got[0].Title != "CamelCase Club" {
			t.Fatalf("q=camelcase: %+v", got)
		}
		got = listAllGroups(t, env.AppEnv, root, url.Values{"q": {"0%_"}})
		if len(got) != 1 || got[0].Title != "100%_off" {
			t.Fatalf("q=0%%_: %+v", got)
		}
		if got := listAllGroups(t, env.AppEnv, root, url.Values{"q": {"bulk GROUP 1"}}); len(got) != 20 {
			t.Fatalf("q=bulk GROUP 1: %d results, want 20", len(got))
		}
	})

	t.Run("按完整群 ID 搜索", func(t *testing.T) {
		got := listAllGroups(t, env.AppEnv, root, url.Values{"q": {"-1003000042"}})
		if len(got) != 1 || got[0].ChatID != -1003000042 {
			t.Fatalf("q=chat id: %+v", got)
		}
	})

	t.Run("按在群状态和群服务状态筛选", func(t *testing.T) {
		left := listAllGroups(t, env.AppEnv, root, url.Values{"bot_status": {"left"}, "limit": {"7"}})
		present := listAllGroups(t, env.AppEnv, root, url.Values{"bot_status": {"present"}})
		if len(left) != 40 || len(present) != 80 {
			t.Fatalf("left %d, present %d; want 40, 80", len(left), len(present))
		}
		for _, it := range left {
			if it.BotStatus != store.BotStatusLeft || it.Serving || it.LeftAt == nil {
				t.Fatalf("left filter returned %+v", it)
			}
		}
		serving := listAllGroups(t, env.AppEnv, root, url.Values{"serving": {"true"}})
		notServing := listAllGroups(t, env.AppEnv, root, url.Values{"serving": {"false"}})
		if len(serving) != 80 || len(notServing) != 40 {
			t.Fatalf("open mode: serving %d, not serving %d", len(serving), len(notServing))
		}

		code, body := callJSON(t, root, http.MethodPut, env.BaseURL+"/api/root/access-mode", map[string]string{"mode": "allowlist"})
		wantStatus(t, "setAccessMode", code, body, http.StatusOK)
		blocked := rows[1].ChatID
		if err := env.DB.Where("chat_id = ?", blocked).Delete(&store.GroupAllowlistEntry{}).Error; err != nil {
			t.Fatal(err)
		}
		serving = listAllGroups(t, env.AppEnv, root, url.Values{"serving": {"true"}})
		notServing = listAllGroups(t, env.AppEnv, root, url.Values{"serving": {"false"}, "bot_status": {"present"}})
		if len(serving) != 79 || len(notServing) != 1 || notServing[0].ChatID != blocked || notServing[0].Serving {
			t.Fatalf("allowlist mode: serving %d, present-but-not-serving %+v", len(serving), notServing)
		}
		if it := findRootGroup(listAllGroups(t, env.AppEnv, root, url.Values{"q": {strconv.FormatInt(blocked, 10)}}), blocked); it == nil || it.Serving {
			t.Fatalf("blocked group item = %+v", it)
		}
	})

	t.Run("非法游标返回 400", func(t *testing.T) {
		code, body := callJSON(t, root, http.MethodGet, env.BaseURL+"/api/root/groups?cursor=%21%21", nil)
		wantStatus(t, "bad cursor", code, body, http.StatusBadRequest)
	})
}
