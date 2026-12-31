// Package apprise sends messages to chats, phones and mail through the Apprise server an administrator has set up.
package apprise

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/settings"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

// Route is where a message goes: to addresses, or to a configuration that the Apprise server keeps under a key.
type Route struct {
	Mode      Mode
	URLs      string // one per line
	ConfigKey string
	Tag       string // only to the addresses of the configuration with this tag; may be empty
}

//openapi:schema AppriseExternalRoutingMode
type Mode string

const (
	URLs   Mode = "URLS"
	KeyTag Mode = "KEY_TAG"
)

func (m *Mode) UnmarshalText(text []byte) error { return web.OneOf(m, text, URLs, KeyTag) }

type Client struct{ settings *settings.Store }

func NewClient(settings *settings.Store) *Client { return &Client{settings} }

type message struct {
	URLs   []string `json:"urls,omitzero"`
	Title  string   `json:"title"`
	Body   string   `json:"body"`
	Format string   `json:"format"`
	Type   string   `json:"type"`
	Tag    string   `json:"tag,omitzero"`
}

// server is the Apprise server as it is configured at one moment.
type server struct {
	address, token string
	timeout        time.Duration
	verify         bool // its certificate
}

// server returns an error in words for the administrator when there is none to be used.
func (c *Client) server(ctx context.Context) (*server, error) {
	v, err := c.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	s := &server{address: strings.TrimSpace(v.String("system.notifications.apprise.api-url")), verify: v.Bool("system.notifications.apprise.verify-tls"),
		timeout: time.Duration(v.Int("system.notifications.apprise.timeout-ms")) * time.Millisecond}
	switch {
	case !v.Bool("system.notifications.apprise.enabled"):
		return nil, errDisabled
	case s.address == "":
		return nil, errNoServer
	}
	if s.timeout <= 0 {
		s.timeout = 5 * time.Second
	}
	token, err := v.Secret("system.notifications.apprise.auth-token")
	s.token = strings.TrimSpace(token)
	return s, err
}

var (
	errDisabled = errors.New("Apprise notifications are disabled")
	errNoServer = errors.New("Apprise API URL is not configured")
)

// Ready tells whether an administrator has set up a server and switched it on.
func (c *Client) Ready(ctx context.Context) (bool, error) {
	_, err := c.server(ctx)
	if errors.Is(err, errDisabled) || errors.Is(err, errNoServer) {
		return false, nil
	}
	return err == nil, err
}

// Status returns whether messages are switched on, and whether there is an address of a server.
func (c *Client) Status(ctx context.Context) (enabled, configured bool, err error) {
	v, err := c.settings.Get(ctx)
	if err != nil {
		return false, false, err
	}
	return v.Bool("system.notifications.apprise.enabled"), strings.TrimSpace(v.String("system.notifications.apprise.api-url")) != "", nil
}

// Send returns why a message was not delivered, in words for the administrator.
func (c *Client) Send(ctx context.Context, to Route, title, body string) error {
	_, err := c.send(ctx, to, title, body)
	return err
}

// Result is what came out of a test.
//
//openapi:schema AppriseTestResponse
type Result struct {
	Success bool   `json:"success"`
	Status  int    `json:"statusCode"` // of HTTP, 0 when there was no answer
	Detail  string `json:"detail"`
}

// Try sends a message and tells how that went.
func (c *Client) Try(ctx context.Context, to Route, title, body string) Result {
	status, err := c.send(ctx, to, title, body)
	if err != nil {
		return Result{false, status, err.Error()}
	}
	return Result{true, status, "Delivered"}
}

// Test sends a message for somebody who sets this up, or only asks whether the server is there when no destination is given.
func (c *Client) Test(ctx context.Context, to Route, title, body string) Result {
	if strings.TrimSpace(title) == "" {
		title = "GeoPulse Apprise Test"
	}
	if strings.TrimSpace(body) == "" {
		body = "Apprise test notification from GeoPulse"
	}
	if to.Mode != KeyTag && strings.TrimSpace(to.URLs) == "" {
		return c.Ping(ctx)
	}
	return c.Try(ctx, to, title, body)
}

// Ping only asks whether there is a server that accepts the token.
func (c *Client) Ping(ctx context.Context) Result {
	s, err := c.server(ctx)
	if err != nil {
		return Result{false, 0, err.Error()}
	}
	status, _, err := s.do(ctx, http.MethodGet, strings.TrimSuffix(withScheme(s.address), "/")+"/", nil)
	switch {
	case err != nil:
		return Result{false, 0, err.Error()}
	case status >= 200 && status < 500 && status != http.StatusUnauthorized && status != http.StatusForbidden:
		return Result{true, status, "Apprise endpoint is reachable"}
	}
	return Result{false, status, fmt.Sprintf("Apprise test request failed with HTTP %d", status)}
}

func (c *Client) send(ctx context.Context, to Route, title, body string) (status int, err error) {
	s, err := c.server(ctx)
	if err != nil {
		return 0, err
	}
	address := notifyURL(s.address)
	m := message{Title: title, Body: body, Format: "text", Type: "info"}
	if to.Mode == KeyTag {
		key := strings.TrimSpace(to.ConfigKey)
		if key == "" {
			return 0, errors.New("Apprise config key is not configured")
		}
		address += "/" + strings.ReplaceAll(url.QueryEscape(key), "+", "%20")
		m.Tag = strings.TrimSpace(to.Tag)
	} else if m.URLs, err = ParseURLs(to.URLs); err != nil {
		return 0, err
	} else if len(m.URLs) == 0 {
		return 0, errors.New("No destination URLs provided")
	}
	text, err := json.Marshal(m)
	if err != nil {
		return 0, err
	}
	status, answer, err := s.do(ctx, http.MethodPost, address, text)
	if err != nil || status/100 == 2 {
		return status, err
	}
	return status, fmt.Errorf("HTTP %d: %s", status, answer)
}

// do returns the beginning of the answer.
func (s *server) do(ctx context.Context, method, address string, body []byte) (status int, answer string, err error) {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if s.token != "" {
		r.Header.Set("X-API-Key", s.token)
	}
	// Messages are rare, so no connection is kept, and a change of the settings needs no new client.
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{InsecureSkipVerify: !s.verify}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(r)
	if e, ok := errors.AsType[*url.Error](err); ok {
		return 0, "", e.Err // without the address, which may contain a key
	}
	defer response.Body.Close()
	const most = 240
	text, _ := io.ReadAll(io.LimitReader(response.Body, most+1))
	if len(text) > most {
		text = append(text[:most], "..."...)
	}
	return response.StatusCode, string(text), nil
}

func withScheme(server string) string {
	if !strings.HasPrefix(server, "http://") && !strings.HasPrefix(server, "https://") {
		return "http://" + server
	}
	return server
}

// notifyURL accepts the address of the server with or without the scheme and the path.
func notifyURL(server string) string {
	return strings.TrimSuffix(strings.TrimSuffix(withScheme(server), "/"), "/notify") + "/notify"
}

var destination = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*://.+$`)

// ParseURLs reads addresses like tgram://token/chat, one per line. The error is for the user.
func ParseURLs(text string) ([]string, error) {
	var urls []string
	for i, line := range regexp.MustCompile(`\r\n|[\n\v\f\r\x{85}\x{2028}\x{2029}]`).Split(text, -1) {
		switch line = strings.TrimSpace(line); {
		case line == "":
		case strings.ContainsAny(line, ",;"):
			return nil, fmt.Errorf("Destination line %d must contain exactly one URL. Use one destination per line.", i+1)
		case !destination.MatchString(line):
			return nil, fmt.Errorf("Destination line %d must be a valid URL in the format scheme://...", i+1)
		default:
			urls = append(urls, line)
		}
	}
	return urls, nil
}
