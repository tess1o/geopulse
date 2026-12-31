// Package outbound sends requests to servers whose address a user has entered. Servers in the home network are fine, but not
// the addresses where cloud providers tell a machine its own credentials.
package outbound

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"
)

var metadata = []netip.Addr{
	netip.MustParseAddr("169.254.169.254"), netip.MustParseAddr("169.254.170.2"), netip.MustParseAddr("169.254.170.23"),
	netip.MustParseAddr("100.100.100.200"), netip.MustParseAddr("fd00:ec2::254"), netip.MustParseAddr("fd00:ec2::23"),
}

// RefusedError tells the user why an address is not allowed.
type RefusedError string

func (e RefusedError) Error() string { return string(e) }

const errMetadata = RefusedError("This server address is not allowed: it points to a cloud metadata endpoint")

func isMetadata(a netip.Addr) bool { return slices.Contains(metadata, a.Unmap().WithZone("")) }

// Check returns a RefusedError when an address must not be used. A name that cannot be resolved now is allowed.
func Check(ctx context.Context, address string) error {
	u, err := url.Parse(strings.TrimSpace(address))
	switch {
	case err != nil:
		return RefusedError("The server URL is not a valid URL")
	case !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https"):
		return RefusedError("The server URL must start with http:// or https://")
	case u.Hostname() == "":
		return RefusedError("The server URL has no host")
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	if err == nil && slices.ContainsFunc(addresses, isMetadata) {
		return errMetadata
	}
	return nil
}

// NewClient returns a client that checks again when it connects, because a name may lead somewhere else by then, and so
// may a redirect.
func NewClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: timeout, Control: func(_, address string, _ syscall.RawConn) error {
		if to, err := netip.ParseAddrPort(address); err == nil && isMetadata(to.Addr()) {
			return errMetadata
		}
		return nil
	}}
	return &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: dialer.DialContext,
		TLSHandshakeTimeout: timeout, IdleConnTimeout: time.Minute, ForceAttemptHTTP2: true}}
}
