package geocode

import (
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

// proxy is the SOCKS5 server that all requests to providers go through, except to some hosts. It resolves the names of the
// providers, so nothing about them leaves this machine another way.
type proxy struct {
	url    *url.URL // nil for none
	bypass []string // patterns with *
}

var (
	hostName      = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
	ipv6          = regexp.MustCompile(`^[0-9a-f.]*:[0-9a-f:.]*$`)
	bypassPattern = regexp.MustCompile(`^([a-z0-9*.-]+|[0-9a-f:.*]*:[0-9a-f:.*]*)$`)
)

// readProxy fails when the proxy is on but its settings are wrong. Then no request may be sent, least of all directly.
func readProxy(v settings.Values) (proxy, error) {
	password, err := v.Secret("geocoding.proxy.password")
	if err != nil {
		return proxy{}, err
	}
	return newProxy(func(name string) string {
		if name == "password" {
			return password
		}
		return strings.TrimSpace(v.String("geocoding.proxy." + name))
	})
}

func newProxy(option func(name string) string) (proxy, error) {
	if !strings.EqualFold(option("enabled"), "true") {
		return proxy{}, nil
	}
	host, port := bare(option("host")), option("port")
	switch {
	case host == "":
		return proxy{}, failure{message: "Geocoding proxy host is required when the proxy is enabled."}
	case !hostName.MatchString(host) && !ipv6.MatchString(host):
		return proxy{}, failure{message: "Geocoding proxy host must be a host name or IP address, without a scheme, port or credentials: '" + option("host") + "'."}
	}
	if port == "" {
		port = "1080"
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return proxy{}, failure{message: "Geocoding proxy port must be between 1 and 65535, not '" + port + "'."}
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	p := proxy{url: &url.URL{Scheme: "socks5", Host: host + ":" + port}}
	username, password := option("username"), option("password")
	if (username == "") != (password == "") {
		return proxy{}, failure{message: "SOCKS5 proxy authentication needs both a username and a password."}
	}
	if username != "" {
		p.url.User = url.UserPassword(username, password)
	}
	for text := range strings.SplitSeq(option("non-proxy-hosts"), ",") {
		pattern := bare(text)
		if pattern == "" {
			continue
		}
		if !bypassPattern.MatchString(pattern) {
			return proxy{}, failure{message: "Unsupported geocoding proxy bypass entry '" + strings.TrimSpace(text) + "'. Use host names, IP addresses or * wildcards " +
				"such as *.lan or 192.168.*; CIDR ranges, ports and URLs are not supported."}
		}
		p.bypass = append(p.bypass, pattern)
	}
	return p, nil
}

// bare is a host in lower case without the brackets of an IPv6 address.
func bare(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if inner, ok := strings.CutPrefix(host, "["); ok && strings.HasSuffix(inner, "]") {
		return strings.TrimSuffix(inner, "]")
	}
	return host
}

// forHost returns the proxy for requests to a host, or nil when they are sent directly.
func (p proxy) forHost(host string) *url.URL {
	host = bare(host)
	for _, pattern := range p.bypass {
		if matched, err := path.Match(pattern, host); matched && err == nil {
			return nil
		}
	}
	return p.url
}
