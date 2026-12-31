package geocode

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tess1o/geopulse/backend-go/internal/health"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

func (g *Geocoder) headersOf(c *Custom) (map[string]string, error) {
	if c.HeadersJSON == nil || strings.TrimSpace(*c.HeadersJSON) == "" {
		return nil, nil
	}
	if c.HeadersKeyID == nil {
		return nil, errors.New("custom geocoding headers lack a key ID")
	}
	value, err := g.cipher.Decrypt(*c.HeadersJSON, *c.HeadersKeyID)
	if err != nil {
		return nil, err
	}
	var headers map[string]string
	if err := json.Unmarshal([]byte(value), &headers); err != nil {
		return nil, errors.New("invalid custom geocoding headers")
	}
	return headers, nil
}

func (g *Geocoder) reverse(ctx context.Context, name string, at Position, all bool) ([]Candidate, error) {
	return g.ask(ctx, name, func(p *provider, _ settings.Values) (string, url.Values, error) {
		most := 1
		if all {
			most = 10
		}
		path, query := p.protocol.reverse(p, at.Lat, at.Lon, most)
		return path, query, nil
	}, &at, all)
}

// Search finds named places using the configured primary and fallback providers.
func (g *Geocoder) Search(ctx context.Context, text string, near *Position, count int) ([]Candidate, error) {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) < 2 {
		return []Candidate{}, nil
	}
	if near != nil && !valid(near.Lat, near.Lon) {
		return nil, failure{message: "Invalid coordinates"}
	}
	limit := min(20, max(1, count))
	return anyone(ctx, g, func(name string) ([]Candidate, error) {
		results, err := g.ask(ctx, name, func(p *provider, v settings.Values) (string, url.Values, error) {
			if p.key == "nominatim" && !v.Bool("geocoding.nominatim.public-host-forward-search-enabled") {
				u, err := url.Parse(strings.TrimSpace(p.url))
				if err == nil && strings.EqualFold(strings.TrimSuffix(u.Hostname(), "."), publicNominatim) {
					return "", nil, failure{message: "Nominatim forward search is disabled for public host by configuration", settings: true, publicServer: true}
				}
			}
			path, query := p.protocol.search(p, text, near, limit)
			return path, query, nil
		}, nil, true)
		return results[:min(limit, len(results))], err
	})
}

func (g *Geocoder) ask(ctx context.Context, name string, makeRequest func(*provider, settings.Values) (string, url.Values, error), at *Position, all bool) (result []Candidate, err error) {
	v, err := g.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	key := strings.ToLower(strings.TrimSpace(name))
	defer func() {
		if ctx.Err() != nil || key == "" {
			return
		}
		switch {
		case err == nil:
			g.health.Succeeded(ctx, health.Geocoding, key)
		case errors.Is(err, errCircuitOpen):
			g.health.Failed(ctx, health.Geocoding, key, health.CircuitOpen, "CIRCUIT_OPEN", err.Error())
		default:
			g.health.Failed(ctx, health.Geocoding, key, health.Unavailable, "GeocodingException", err.Error())
		}
	}()
	p, err := g.provider(ctx, v, name)
	if err != nil {
		return nil, err
	}
	through, err := readProxy(v)
	if err != nil {
		return nil, err
	}
	path, query, err := makeRequest(p, v)
	if err != nil {
		return nil, err
	}
	request := func() ([]Candidate, error) {
		answer, err := g.client.get(ctx, through, p, path, query)
		if err != nil {
			return nil, err
		}
		places, err := p.protocol.read(answer)
		if err != nil {
			return nil, errors.New("invalid geocoding server response")
		}
		candidates, err := p.complete(places, at, all)
		if !all && err == nil && len(candidates) == 0 {
			err = errors.New("the geocoding server returned no addresses")
		}
		return candidates, err
	}
	l := g.limits[p.key]
	if l == nil {
		result, err = request()
	} else {
		result, err = g.retry(ctx, l, request)
	}
	if err != nil {
		err = failure{message: p.name + " geocoding failed", cause: err}
	}
	return result, err
}

func (g *Geocoder) retry(ctx context.Context, l *limit, request func() ([]Candidate, error)) ([]Candidate, error) {
	for attempt := 0; ; attempt++ {
		select {
		case l.slots <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		allowed, generation := l.circuit.allow(time.Now())
		if !allowed {
			<-l.slots
			return nil, errCircuitOpen
		}
		result, err := request()
		l.circuit.done(generation, err == nil, time.Now())
		<-l.slots
		if err == nil || attempt >= g.cfg.Retries {
			return result, err
		}
		delay := g.cfg.RetryDelay
		if jitter := g.cfg.RetryJitter; jitter > 0 {
			delay += time.Duration((rand.Float64()*2 - 1) * float64(jitter))
		}
		if err := wait(ctx, delay); err != nil {
			return nil, err
		}
	}
}

func wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
