package clientinfo

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

type Resolver struct {
	trusted []netip.Prefix
}

func NewResolver(trusted []netip.Prefix) *Resolver {
	return &Resolver{trusted: trusted}
}

func (r *Resolver) isTrusted(addr netip.Addr) bool {
	for _, p := range r.trusted {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func (r *Resolver) ClientIP(req *http.Request) netip.Addr {
	remote := parseRemoteAddr(req.RemoteAddr)
	if !remote.IsValid() || !r.isTrusted(remote) {
		return remote
	}
	values := req.Header.Values("X-Forwarded-For")
	if len(values) == 0 {
		return remote
	}
	var hops []netip.Addr
	for _, v := range values {
		for part := range strings.SplitSeq(v, ",") {
			addr, err := netip.ParseAddr(strings.TrimSpace(part))
			if err != nil {
				return remote
			}
			hops = append(hops, addr.Unmap())
		}
	}
	// 从右向左：最右侧由离我们最近的可信代理追加，左侧的内容客户端可以任意伪造。
	for _, hop := range slices.Backward(hops) {
		if !r.isTrusted(hop) {
			return hop
		}
	}
	return remote
}

func parseRemoteAddr(s string) netip.Addr {
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap()
	}
	host := s
	if h, _, err := net.SplitHostPort(s); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return addr.Unmap()
}

func Bucket(addr netip.Addr) string {
	addr = addr.Unmap()
	if addr.Is4() || !addr.IsValid() {
		return addr.String()
	}
	// IPv6 用户通常拿到整段 /64，按单个地址分桶等于没有限流。
	p, _ := addr.WithZone("").Prefix(64)
	return p.String()
}

type Info struct {
	IP        netip.Addr
	UserAgent string
	Browser   string
}

type ctxKey struct{}

func WithInfo(ctx context.Context, info Info) context.Context {
	return context.WithValue(ctx, ctxKey{}, info)
}

func FromContext(ctx context.Context) (Info, bool) {
	info, ok := ctx.Value(ctxKey{}).(Info)
	return info, ok
}
