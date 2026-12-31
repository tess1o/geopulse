package weather

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// provider is a weather server as it is configured at one moment.
type provider struct {
	service
	key, name         string
	enabled           bool
	forecast, archive string // addresses; the second one is for the past
	secret            string
	needsSecret       bool
	connect, read     time.Duration
}

// service is what differs between the providers.
type service interface {
	// hourly is the request for the weather in some hours, the earliest first.
	hourly(p *provider, at position, hours []time.Time) (address string, query url.Values)
	// tests are requests that show whether both addresses work.
	tests(p *provider) (forecast, archive string, forecastQuery, archiveQuery url.Values)
	// parse reads an answer. It may have other hours as well.
	parse(answer []byte) (map[time.Time]*sample, error)
	// archiveName is what the second address is called.
	archiveName() string
}

type position struct{ lat, lon float64 }

func (p *provider) usable() bool {
	return p.enabled && p.forecast != "" && p.archive != "" && (p.secret != "" || !p.needsSecret)
}

// sample is the weather at a place in one hour.
type sample struct {
	providerLat, providerLon *float64 // of the grid of the provider
	timezone                 *string
	code                     *int // as the WMO defines them

	temperature, apparentTemperature, humidity, precipitation, rain, snowfall, cloudCover, windSpeed, windGust, windDirection, pressure *float64
}

type kind string

const (
	overQuota     kind = "QUOTA_EXCEEDED"
	misconfigured kind = "CONFIG_ERROR"
	unavailable   kind = "PROVIDER_UNAVAILABLE"
	noData        kind = "NO_DATA"
	invalidAnswer kind = "INVALID_RESPONSE"
)

// failure is why there is no weather. What is done next depends on the kind.
type failure struct {
	kind    kind
	status  int        // of HTTP, or 0
	retryAt *time.Time // when the provider says so
	text    string     // without the API key and the place
	badTLS  bool       // trying again at once may help
}

func (f *failure) Error() string { return f.text }

func (f *failure) code() string {
	if f.status > 0 {
		return "HTTP_" + strconv.Itoa(f.status)
	}
	return string(f.kind)
}

const maxAnswer = 4 << 20

// ask returns the weather in the hours the provider knows. Every error is a *failure, except for the end of the context.
func (p *provider) ask(ctx context.Context, at position, hours []time.Time) (map[time.Time]*sample, error) {
	address, query := p.hourly(p, at, hours)
	answer, _, err := p.get(ctx, address, query)
	if err != nil {
		return nil, err
	}
	all, err := p.parse(answer)
	if err != nil {
		return nil, &failure{kind: invalidAnswer, text: p.name + " sent an answer that cannot be read: " + err.Error()}
	}
	wanted := map[time.Time]*sample{}
	for _, hour := range hours {
		if s := all[hour]; s != nil {
			wanted[hour] = s
		}
	}
	if len(wanted) == 0 {
		return nil, &failure{kind: noData, text: "Provider response did not include any requested hour"}
	}
	return wanted, nil
}

func (p *provider) get(ctx context.Context, address string, query url.Values) (answer []byte, status int, err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"?"+query.Encode(), nil)
	if err != nil || request.URL.Host == "" {
		return nil, 0, &failure{kind: misconfigured, text: p.name + " URL is invalid"}
	}
	client := http.Client{Timeout: p.connect + p.read, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DisableKeepAlives: true, ForceAttemptHTTP2: true,
		DialContext: (&net.Dialer{Timeout: p.connect}).DialContext, TLSHandshakeTimeout: p.connect}}
	response, err := client.Do(request)
	if err == nil {
		defer response.Body.Close()
		if answer, err = io.ReadAll(io.LimitReader(response.Body, maxAnswer)); err == nil {
			if response.StatusCode/100 == 2 {
				return answer, response.StatusCode, nil
			}
			return nil, response.StatusCode, p.refused(response, string(answer))
		}
	}
	if ctx.Err() != nil {
		return nil, 0, ctx.Err()
	}
	if e, ok := errors.AsType[*url.Error](err); ok {
		err = e.Err // the whole message has the place and the API key
	}
	return nil, 0, &failure{kind: unavailable, text: p.name + " request failed: " + err.Error(), badTLS: isTLS(err)}
}

func isTLS(err error) bool {
	_, record := errors.AsType[tls.RecordHeaderError](err)
	_, alert := errors.AsType[tls.AlertError](err)
	_, certificate := errors.AsType[*tls.CertificateVerificationError](err)
	_, unknown := errors.AsType[x509.UnknownAuthorityError](err)
	return record || alert || certificate || unknown || strings.Contains(err.Error(), "TLS handshake") || strings.Contains(err.Error(), "remote error: tls")
}

func (p *provider) refused(r *http.Response, body string) *failure {
	f := &failure{status: r.StatusCode, retryAt: retryAt(r.Header), text: strings.TrimSpace(body)}
	if f.text == "" || strings.HasPrefix(f.text, "<") { // nothing, or a page
		f.text = fmt.Sprintf("%s returned HTTP %d", p.name, r.StatusCode)
	}
	if p.secret != "" {
		f.text = strings.ReplaceAll(f.text, p.secret, "***")
	}
	says := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(strings.ToLower(f.text), word) {
				return true
			}
		}
		return false
	}
	switch {
	case r.StatusCode == http.StatusTooManyRequests || says("quota", "rate limit", "rate-limit", "too many requests"):
		f.kind = overQuota
	case r.StatusCode == http.StatusBadRequest || r.StatusCode == http.StatusUnauthorized || r.StatusCode == http.StatusForbidden || r.StatusCode == http.StatusNotFound:
		f.kind = misconfigured
	case r.StatusCode >= 500:
		f.kind = unavailable
	case says("no data", "not available"):
		f.kind = noData
	default:
		f.kind = invalidAnswer
	}
	return f
}

func retryAt(h http.Header) *time.Time {
	for _, header := range []string{"Retry-After", "Ratelimit-Reset"} {
		value := strings.TrimSpace(h.Get(header))
		if seconds, err := strconv.ParseInt(value, 10, 32); err == nil {
			return new(time.Now().Add(time.Duration(max(0, seconds)) * time.Second))
		}
		if at, err := http.ParseTime(value); err == nil {
			return &at
		}
	}
	return nil
}

func number(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
