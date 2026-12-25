package llmclient

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/testutil/fakellm"
)

func httpProxy(t *testing.T) (*url.URL, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		out := r.Clone(r.Context())
		out.RequestURI = ""
		resp, err := http.DefaultTransport.RoundTrip(out)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, vs := range resp.Header {
			w.Header()[k] = vs
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return u, &hits
}

// Only what Go's client sends: version 5, no auth, CONNECT to an IPv4 or domain address.
func socks5Proxy(t *testing.T) (*url.URL, *atomic.Int64) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	var hits atomic.Int64
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 262)
				if _, err := io.ReadFull(c, buf[:2]); err != nil {
					return
				}
				if _, err := io.ReadFull(c, buf[:buf[1]]); err != nil {
					return
				}
				_, _ = c.Write([]byte{5, 0})
				if _, err := io.ReadFull(c, buf[:4]); err != nil {
					return
				}
				var host string
				switch buf[3] {
				case 1:
					if _, err := io.ReadFull(c, buf[:4]); err != nil {
						return
					}
					host = net.IP(buf[:4]).String()
				case 3:
					if _, err := io.ReadFull(c, buf[:1]); err != nil {
						return
					}
					n := int(buf[0])
					if _, err := io.ReadFull(c, buf[:n]); err != nil {
						return
					}
					host = string(buf[:n])
				default:
					return
				}
				if _, err := io.ReadFull(c, buf[:2]); err != nil {
					return
				}
				port := binary.BigEndian.Uint16(buf[:2])
				up, err := net.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(int(port))))
				if err != nil {
					_, _ = c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
					return
				}
				defer up.Close()
				hits.Add(1)
				_, _ = c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
				go func() { _, _ = io.Copy(up, c) }()
				_, _ = io.Copy(c, up)
			}(c)
		}
	}()
	u, _ := url.Parse("socks5://" + ln.Addr().String())
	return u, &hits
}

func TestProxy(t *testing.T) {
	s := fakellm.New(t)
	c := New(Options{Timeout: 2 * time.Second, Version: "test"})
	ctx := context.Background()
	for name, mk := range map[string]func(*testing.T) (*url.URL, *atomic.Int64){"http": httpProxy, "socks5": socks5Proxy} {
		t.Run(name, func(t *testing.T) {
			p, hits := mk(t)
			tgt := Target{Protocol: ProtocolOpenAI, BaseURL: s.OpenAIURL(), Key: fakellm.Key, Proxy: p}
			if _, err := c.ListModels(ctx, tgt); err != nil {
				t.Fatalf("through proxy: %v", err)
			}
			if hits.Load() == 0 {
				t.Fatal("proxy was not used")
			}
			before := hits.Load()
			tgt.Proxy = nil
			if _, err := c.ListModels(ctx, tgt); err != nil {
				t.Fatalf("direct: %v", err)
			}
			if hits.Load() != before {
				t.Fatal("request without a proxy went through the proxy")
			}
		})
	}
}

func TestProxyUnreachable(t *testing.T) {
	s := fakellm.New(t)
	c := New(Options{Timeout: 2 * time.Second})
	p, _ := url.Parse("socks5://127.0.0.1:1")
	_, err := c.ListModels(context.Background(), Target{Protocol: ProtocolOpenAI, BaseURL: s.OpenAIURL(), Key: fakellm.Key, Proxy: p})
	var ue *Error
	if !errors.As(err, &ue) || ue.Kind != KindTimeoutNetwork {
		t.Fatalf("got %v", err)
	}
}
