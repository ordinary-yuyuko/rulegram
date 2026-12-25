package llmclient

import (
	"net/http"
	"net/url"
	"sync"
)

const (
	ProxyHTTP    = "http"
	ProxyHTTPS   = "https"
	ProxySOCKS5  = "socks5"
	ProxySOCKS5H = "socks5h"
)

func ProxySchemeSupported(scheme string) bool {
	switch scheme {
	case ProxyHTTP, ProxyHTTPS, ProxySOCKS5, ProxySOCKS5H:
		return true
	}
	return false
}

// Only the latest proxy keeps a client: Root changes it rarely, and dropping the old one closes its idle
// connections instead of leaking a transport per value ever set.
type proxiedClient struct {
	mu  sync.Mutex
	key string
	hc  *http.Client
}

func (c *Client) httpClient(proxy *url.URL) *http.Client {
	if proxy == nil {
		return c.hc
	}
	base, ok := c.hc.Transport.(*http.Transport)
	if !ok {
		// A test transport that is not an *http.Transport has nowhere to put a proxy.
		return c.hc
	}
	key := proxy.String()
	p := &c.proxied
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.hc != nil && p.key == key {
		return p.hc
	}
	if p.hc != nil {
		p.hc.CloseIdleConnections()
	}
	tr := base.Clone()
	tr.Proxy = http.ProxyURL(proxy)
	p.key = key
	p.hc = &http.Client{Transport: tr, CheckRedirect: c.hc.CheckRedirect}
	return p.hc
}
