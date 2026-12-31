package oidc

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

// client sends requests to providers. It trusts the certificates of the setting auth.oidc.tls.ca-cert-path in addition to
// those of the system, and notices when the setting or the file changes.
type client struct {
	settings *settings.Store

	mu       sync.Mutex
	http     *http.Client
	path     string
	modified time.Time
}

const (
	connectTimeout = 10 * time.Second
	answerTimeout  = 30 * time.Second
	maxAnswer      = 1 << 20
)

func (c *client) get(ctx context.Context, address string, answer any) error {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	return c.send(r, answer)
}

func (c *client) post(ctx context.Context, address string, form url.Values, answer any) error {
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.send(r, answer)
}

func (c *client) send(r *http.Request, answer any) error {
	r.Header.Set("Accept", "application/json")
	sender, err := c.current(r.Context())
	if err != nil {
		return err
	}
	response, err := sender.Do(r)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode/100 != 2 {
		return fmt.Errorf("%s %s: status %d", r.Method, r.URL.Redacted(), response.StatusCode)
	}
	if err := json.UnmarshalRead(io.LimitReader(response.Body, maxAnswer), answer); err != nil {
		return fmt.Errorf("%s %s: %w", r.Method, r.URL.Redacted(), err)
	}
	return nil
}

// current returns the HTTP client for the certificates that are configured now.
func (c *client) current(ctx context.Context) (*http.Client, error) {
	v, err := c.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	path := strings.TrimSpace(v.String("auth.oidc.tls.ca-cert-path"))
	var modified time.Time
	if path != "" {
		file, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("CA certificates for OIDC: %w", err)
		}
		modified = file.ModTime()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.http != nil && c.path == path && c.modified.Equal(modified) {
		return c.http, nil
	}
	trusted, err := trustedWith(path)
	if err != nil {
		return nil, fmt.Errorf("CA certificates for OIDC: %w", err)
	}
	if c.http != nil {
		c.http.CloseIdleConnections()
	}
	c.path, c.modified = path, modified
	c.http = &http.Client{
		Timeout: answerTimeout,
		Transport: &http.Transport{
			Proxy:           http.ProxyFromEnvironment,
			DialContext:     (&net.Dialer{Timeout: connectTimeout}).DialContext,
			TLSClientConfig: &tls.Config{RootCAs: trusted}, IdleConnTimeout: time.Minute, ForceAttemptHTTP2: true,
		},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 10 || via[0].URL.Scheme == "https" && r.URL.Scheme != "https" {
				return errors.New("redirect is not followed")
			}
			return nil
		},
	}
	return c.http, nil
}

// trustedWith returns nil, which means the certificates of the system, when there is no file.
func trustedWith(path string) (*x509.CertPool, error) {
	if path == "" {
		return nil, nil
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	pool, err := x509.SystemCertPool()
	if err != nil {
		return nil, err
	}
	if !pool.AppendCertsFromPEM(text) {
		return nil, fmt.Errorf("%s has no certificates", path)
	}
	return pool, nil
}
