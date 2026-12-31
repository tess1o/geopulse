package web

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/config"
)

type clientIPKey struct{}

func peerAddress(r *http.Request) netip.Addr {
	if peer, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		return peer.Addr().Unmap()
	}
	ip, _ := netip.ParseAddr(r.RemoteAddr)
	return ip.Unmap()
}

func forwardAddress(r *http.Request, proxy config.Proxy) *http.Request {
	if !proxy.ForwardAddress {
		return r
	}
	first, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ",")
	for _, value := range []string{first, r.Header.Get("X-Real-IP")} {
		if ip, err := netip.ParseAddr(strings.TrimSpace(value)); err == nil {
			if trustsPeer(r, proxy.Trusted) {
				return r.WithContext(context.WithValue(r.Context(), clientIPKey{}, ip.Unmap().String()))
			}
			break
		}
	}
	return r
}

func trustsPeer(r *http.Request, trusted []config.ProxyPeer) bool {
	addr := peerAddress(r)
	if !addr.IsValid() || len(trusted) == 0 {
		return addr.IsValid()
	}
	peer, _ := netip.ParseAddrPort(r.RemoteAddr)
	for _, rule := range trusted {
		if rule.Port == 0 || rule.Port == peer.Port() {
			if rule.Network.Contains(addr) {
				return true
			}
			if rule.Host == "" {
				continue
			}
			ctx, cancel := context.WithTimeout(r.Context(), time.Second)
			ips, _ := net.DefaultResolver.LookupNetIP(ctx, "ip", rule.Host)
			cancel()
			for _, ip := range ips {
				if ip.Unmap() == addr {
					return true
				}
			}
		}
	}
	return false
}
