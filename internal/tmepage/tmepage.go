package tmepage

import (
	"bytes"
	"context"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const productionBase = "https://t.me"

type Status string

const (
	StatusOK       Status = "ok"
	StatusNotFound Status = "not_found"
	StatusFailed   Status = "failed"
)

type Page struct{ Title, Description, Extra, Kind string }

type Options struct {
	BaseURL  string
	Timeout  time.Duration
	MaxBytes int64
	Client   *http.Client
}

type Client struct{ o Options }

func New(o Options) *Client {
	if o.BaseURL == "" {
		o.BaseURL = productionBase
	}
	o.BaseURL = strings.TrimRight(o.BaseURL, "/")
	if o.Timeout <= 0 {
		o.Timeout = 5 * time.Second
	}
	if o.MaxBytes <= 0 {
		o.MaxBytes = 512 << 10
	}
	if o.Client == nil {
		// 地址由消息里的文字拼出来，跟随跳转就能被引去访问任意地址；所以不跟随跳转，主机也写死。
		o.Client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	return &Client{o: o}
}

var (
	usernamePath = regexp.MustCompile(`^/[a-z0-9_]{1,32}$`)
	invitePath   = regexp.MustCompile(`^/(\+|joinchat/)[A-Za-z0-9_-]{1,64}$`)
	usernameKey  = regexp.MustCompile(`^[A-Za-z0-9_]{1,32}$`)
	inviteCode   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

func PageURL(key, text string) (string, bool) {
	switch {
	case strings.HasPrefix(key, "username:"):
		name := strings.TrimPrefix(key, "username:")
		if !usernameKey.MatchString(name) {
			return "", false
		}
		return productionBase + "/" + strings.ToLower(name), true
	case strings.HasPrefix(key, "invite:"):
		code := strings.TrimPrefix(key, "invite:")
		if !inviteCode.MatchString(code) {
			return "", false
		}
		if strings.Contains(text, "joinchat/") {
			return productionBase + "/joinchat/" + code, true
		}
		return productionBase + "/+" + code, true
	}
	return "", false
}

func (c *Client) Fetch(ctx context.Context, url string) (Page, Status) {
	path, ok := strings.CutPrefix(url, productionBase)
	if !ok || (!usernamePath.MatchString(path) && !invitePath.MatchString(path)) {
		return Page{}, StatusFailed
	}
	ctx, cancel := context.WithTimeout(ctx, c.o.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.o.BaseURL+path, nil)
	if err != nil {
		return Page{}, StatusFailed
	}
	// 种类按英文的按钮字和人数说明判断，换了语言就全落到「不知道」。
	req.Header.Set("Accept-Language", "en")
	resp, err := c.o.Client.Do(req)
	if err != nil {
		return Page{}, StatusFailed
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Page{}, StatusFailed
	}
	if media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type")); err != nil || media != "text/html" {
		return Page{}, StatusFailed
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, c.o.MaxBytes+1))
	if err != nil || int64(len(raw)) > c.o.MaxBytes {
		return Page{}, StatusFailed
	}
	page, found, err := parse(bytes.NewReader(raw))
	if err != nil {
		return Page{}, StatusFailed
	}
	if !found {
		return Page{}, StatusNotFound
	}
	return page, StatusOK
}
