package geocode

import (
	"slices"
	"strings"
	"testing"
)

func TestProxySettings(t *testing.T) {
	for _, tt := range []struct {
		name   string
		values map[string]string
		want   string
	}{
		{"disabled", map[string]string{"enabled": "false", "host": "not a host", "port": "99999"}, ""},
		{"default port", map[string]string{"enabled": "true", "host": "Proxy.LAN"}, "proxy.lan:1080"},
		{"IPv4", map[string]string{"enabled": "true", "host": "10.0.0.5", "port": "4000"}, "10.0.0.5:4000"},
		{"bracketed IPv6", map[string]string{"enabled": "true", "host": "[::1]"}, "[::1]:1080"},
		{"IPv6", map[string]string{"enabled": "true", "host": "fd00::5"}, "[fd00::5]:1080"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p, err := newProxy(func(k string) string { return tt.values[k] })
			if err != nil {
				t.Fatal(err)
			}
			host := p.forHost("nominatim.openstreetmap.org")
			if tt.want == "" && host != nil || tt.want != "" && (host == nil || host.Host != tt.want || host.Scheme != "socks5" || host.User != nil) {
				t.Fatalf("proxy: %v, wanted %q", host, tt.want)
			}
		})
	}
}

func TestProxySettingsRejectBadValues(t *testing.T) {
	cases := map[string][]string{
		"host":            {"", "socks5://proxy.lan", "proxy.lan:1080", "user:pass@proxy.lan", "proxy lan", "proxy.lan/path"},
		"port":            {"0", "65536", "abc"},
		"non-proxy-hosts": {"localhost,10.0.0.0/8", "proxy.lan:8080", "http://nominatim.lan", "photon (home)"},
		"username":        {"geo"},
		"password":        {"secret"},
	}
	for key, values := range cases {
		for _, value := range values {
			p, err := newProxy(func(k string) string {
				if k == key {
					return value
				}
				return map[string]string{"enabled": "true", "host": "proxy.lan"}[k]
			})
			if err == nil || p.url != nil {
				t.Errorf("accepted invalid %s %q", key, value)
			}
		}
	}
}

func TestProxyBypassIsCaseInsensitiveAndKeepsLiteralDots(t *testing.T) {
	values := map[string]string{"enabled": "true", "host": "proxy.lan", "username": "geo", "password": " secret with spaces ",
		"non-proxy-hosts": " localhost, *.LAN ,192.168.*,, [::1], *.example.com "}
	p, err := newProxy(func(k string) string { return values[k] })
	if err != nil {
		t.Fatal(err)
	}
	password, ok := p.url.User.Password()
	if !ok || password != values["password"] || strings.Contains(p.url.Redacted(), "secret") ||
		!slices.Equal(p.bypass, []string{"localhost", "*.lan", "192.168.*", "::1", "*.example.com"}) {
		t.Fatal("proxy credentials or bypass settings were changed")
	}
	for _, host := range []string{"localhost", "nominatim.home.lan", "Photon.LAN", "192.168.1.20", "[::1]", "api.example.com"} {
		if p.forHost(host) != nil {
			t.Errorf("%q must bypass the proxy", host)
		}
	}
	for _, host := range []string{"lan", "photon.komoot.io", "10.0.0.1", "fooXexampleYcom", "192X168Y999"} {
		if p.forHost(host) == nil {
			t.Errorf("%q must use the proxy", host)
		}
	}
}
