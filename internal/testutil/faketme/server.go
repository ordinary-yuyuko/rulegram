package faketme

import (
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const MaxBytes = 512 << 10

type Page struct {
	Title         string
	Description   string
	OGDescription string
	Extra         string
	Button        string
	Verified      bool
}

var (
	User = Page{
		Title:         "Alice",
		Description:   "发财新項木 小白可做 日入5000 + 进群了解 https://t.me/+qSxg1c_Apeo1NGZl",
		OGDescription: "发财新項木 小白可做 日入5000 + 进群了解 https://t.me/+qSxg1c_Apeo1NGZl",
		Extra:         "@alice_example",
		Button:        "Send Message",
	}
	Bot = Page{
		Title:         "Group Help",
		Description:   "日入5000 进群了解",
		OGDescription: "日入5000 进群了解",
		Extra:         "@grouphelp_bot",
		Button:        "Start Bot",
	}
	DefaultBot = Page{
		Title:         "Example Bot",
		OGDescription: "You can contact @examplebot right away.",
		Extra:         "@examplebot",
		Button:        "Start Bot",
	}
	Channel = Page{
		Title:         "Pavel Durov",
		Description:   "Founder of Telegram.",
		OGDescription: "Founder of Telegram.",
		Extra:         "9 937 027 subscribers",
		Button:        "View in Telegram",
		Verified:      true,
	}
	Group = Page{
		Title:         "大秦帝国电子越共发情之⑨吧",
		OGDescription: "You can view and join @KirisameTouhou right away.",
		Extra:         "474 members, 12 online",
		Button:        "View in Telegram",
	}
	Invite = Page{
		Title:         "U享社 · 搬砖USDT赚钱交流群",
		Description:   "🏆专注搬砖5年老平台🏆\n🥇专注高效！稳定！安全🥇\n✅小白轻松上手的搬砖项目✅",
		OGDescription: "🏆专注搬砖5年老平台🏆\t🥇专注高效！稳定！安全🥇\t✅小白轻松上手的搬砖项目✅",
		Extra:         "35 430 members, 609 online",
		Button:        "Join Group",
	}
)

func HTML(p Page) string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html><head><meta charset="utf-8"><title>Telegram</title>`)
	b.WriteString(`<meta property="og:description" content="` + html.EscapeString(p.OGDescription) + `">`)
	b.WriteString(`</head><body><div class="tgme_page">`)
	if p.Title != "" {
		b.WriteString(`<div class="tgme_page_photo"><a href="tg://resolve"><img class="tgme_page_photo_image" src="x.jpg"></a></div>`)
		b.WriteString(`<div class="tgme_page_title" dir="auto">` + "\n  " + `<span dir="auto">` + html.EscapeString(p.Title) + `</span>`)
		if p.Verified {
			b.WriteString(`<i class="verified-icon"> ✔</i>`)
		}
		b.WriteString("\n</div>")
		if p.Extra != "" {
			b.WriteString(`<div class="tgme_page_extra">` + "\n  " + html.EscapeString(p.Extra) + "\n</div>")
		}
		if p.Description != "" {
			lines := strings.Split(p.Description, "\n")
			for i := range lines {
				lines[i] = html.EscapeString(lines[i])
			}
			b.WriteString(`<div class="tgme_page_description " dir="auto">` + strings.Join(lines, "<br/>") + `</div>`)
		}
	} else {
		b.WriteString(`<div class="tgme_page_description">If you have <strong>Telegram</strong>, you can contact <a class="tgme_username_link" href="tg://resolve">@nobody</a> right away.</div>`)
	}
	if p.Button != "" || p.Title == "" {
		button := p.Button
		if button == "" {
			button = "Send Message"
		}
		b.WriteString(`<div class="tgme_page_action"><a class="tgme_action_button_new shine" href="tg://resolve">` + html.EscapeString(button) + `</a></div>`)
	}
	b.WriteString(`</div></body></html>`)
	return b.String()
}

type mode int

const (
	modePage mode = iota
	modeRedirect
	modeNotHTML
	modeHuge
	modeSlow
)

type route struct {
	mode    mode
	page    Page
	release <-chan struct{}
}

type Server struct {
	*httptest.Server

	mu       sync.Mutex
	routes   map[string]route
	requests map[string]int
	headers  map[string][]http.Header
}

func New(t testing.TB) *Server {
	s := &Server{routes: map[string]route{}, requests: map[string]int{}, headers: map[string][]http.Header{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

func (s *Server) set(path string, r route) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.routes[path] = r
}

func (s *Server) SetPage(path string, p Page) { s.set(path, route{mode: modePage, page: p}) }

func (s *Server) SetRedirect(path string) { s.set(path, route{mode: modeRedirect}) }

func (s *Server) SetNotHTML(path string) { s.set(path, route{mode: modeNotHTML, page: Bot}) }

func (s *Server) SetHuge(path string) { s.set(path, route{mode: modeHuge}) }

func (s *Server) SetSlow(path string, release <-chan struct{}) {
	s.set(path, route{mode: modeSlow, page: User, release: release})
}

func (s *Server) Requests(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[path]
}

func (s *Server) Headers(path string) []http.Header {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]http.Header(nil), s.headers[path]...)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	path := r.URL.EscapedPath()
	s.mu.Lock()
	s.requests[path]++
	s.headers[path] = append(s.headers[path], r.Header.Clone())
	rt, ok := s.routes[path]
	s.mu.Unlock()
	if !ok {
		rt = route{mode: modePage}
	}
	switch rt.mode {
	case modeRedirect:
		http.Redirect(w, r, "/redirected", http.StatusFound)
		return
	case modeNotHTML:
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(HTML(rt.page)))
		return
	case modeHuge:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		body := HTML(Channel)
		_, _ = w.Write([]byte(body + strings.Repeat(" ", MaxBytes+1-len(body))))
		return
	case modeSlow:
		select {
		case <-rt.release:
		case <-r.Context().Done():
			return
		}
	case modePage:
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(HTML(rt.page)))
}
