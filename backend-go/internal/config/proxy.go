package config

import (
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

type Proxy struct {
	ForwardAddress bool
	Trusted        []ProxyPeer
}

// ProxyPeer is an IP, a CIDR, or a hostname. An optional port applies to IPs and hostnames.
type ProxyPeer struct {
	Network netip.Prefix
	Host    string
	Port    uint16
}

var hostname = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*$`)

func (r *reader) proxy() Proxy {
	p := Proxy{ForwardAddress: r.enabled("GEOPULSE_PROXY_ADDRESS_FORWARDING", false)}
	const name = "GEOPULSE_TRUSTED_PROXIES"
	for _, entry := range r.list(name, "") {
		if subnet, err := netip.ParsePrefix(entry); err == nil {
			p.Trusted = append(p.Trusted, ProxyPeer{Network: subnet})
			continue
		}
		host := entry
		var port uint16
		if addr, service, err := net.SplitHostPort(entry); err == nil {
			n, err := strconv.ParseUint(service, 10, 16)
			if err != nil || n == 0 {
				r.problem(name, fmt.Sprintf("%q has an invalid port", entry))
				continue
			}
			host, port = addr, uint16(n)
		}
		if addr, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
			addr = addr.Unmap()
			p.Trusted = append(p.Trusted, ProxyPeer{Network: netip.PrefixFrom(addr, addr.BitLen()), Port: port})
		} else if hostname.MatchString(host) {
			p.Trusted = append(p.Trusted, ProxyPeer{Host: host, Port: port})
		} else {
			r.problem(name, fmt.Sprintf("%q is not an IP, CIDR or hostname", entry))
		}
	}
	return p
}
