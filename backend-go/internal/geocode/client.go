package geocode

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/outbound"
)

// client sends the requests to all providers.
type client struct {
	http  *http.Client
	agent string
}

type proxyKey struct{}

func newClient(version string) *client {
	httpClient := outbound.NewClient(10 * time.Second)
	transport := httpClient.Transport.(*http.Transport)
	transport.ResponseHeaderTimeout = 30 * time.Second
	transport.IdleConnTimeout = 30 * time.Second
	transport.Proxy = func(r *http.Request) (*url.URL, error) {
		p, _ := r.Context().Value(proxyKey{}).(proxy)
		through := p.forHost(r.URL.Hostname())
		if through != nil {
			if err := outbound.Check(r.Context(), r.URL.String()); err != nil {
				return nil, err
			}
		}
		return through, nil
	}
	httpClient.Timeout = 45 * time.Second
	httpClient.CheckRedirect = func(r *http.Request, previous []*http.Request) error {
		from := previous[0].URL
		// Custom headers can carry secrets that net/http does not strip across hosts.
		if len(previous) >= 10 || r.URL.Host != from.Host || from.Scheme == "https" && r.URL.Scheme != "https" {
			return http.ErrUseLastResponse
		}
		return nil
	}
	return &client{httpClient, "GeoPulse/" + version + " (+https://github.com/tess1o/geopulse)"}
}

// get returns the answer of a provider. Errors do not contain the address, because it has the coordinates and the API key.
func (c *client) get(ctx context.Context, through proxy, p *provider, path string, query url.Values) ([]byte, error) {
	address := strings.TrimRight(strings.TrimSpace(p.url), "/") + path + "?" + query.Encode()
	r, err := http.NewRequestWithContext(context.WithValue(ctx, proxyKey{}, through), http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("the address of the geocoding server is invalid")
	}
	r.Header.Set("User-Agent", c.agent)
	r.Header.Set("Accept", "application/json")
	for _, headers := range []map[string]string{p.protocol.headers(p), p.extra} {
		for name, value := range headers {
			if value != "" {
				r.Header.Set(name, value)
			}
		}
	}
	response, err := c.http.Do(r)
	if err != nil {
		if e, ok := errors.AsType[*url.Error](err); ok {
			err = e.Err
		}
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the geocoding server answered with status %d", response.StatusCode)
	}
	return io.ReadAll(io.LimitReader(response.Body, 4<<20))
}
