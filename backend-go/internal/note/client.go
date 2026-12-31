package note

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/outbound"
)

// memo is a note on a Memos server.
type memo struct {
	Name       string        `json:"name,omitzero"`
	UID        string        `json:"uid,omitzero"`
	Content    string        `json:"content"`
	Visibility visibility    `json:"visibility,omitzero"`
	CreateTime *time.Time    `json:"createTime,omitzero"`
	UpdateTime *time.Time    `json:"updateTime,omitzero"`
	Snippet    string        `json:"snippet,omitzero"`
	Tags       []string      `json:"tags,omitzero"`
	Location   *memoLocation `json:"location,omitzero"`
}

type memoLocation struct {
	Placeholder *string  `json:"placeholder,omitzero"`
	Latitude    *float64 `json:"latitude,omitzero"`
	Longitude   *float64 `json:"longitude,omitzero"`
}

type memoPage struct {
	Memos         []memo `json:"memos"`
	NextPageToken string `json:"nextPageToken"`
}

const (
	memosTimeout  = 15 * time.Second
	memosPageSize = 100
	memosMaxPages = 1000
	maxMemosPage  = 64 << 20 // bytes
)

type memosClient struct{ http *http.Client }

func newMemosClient() *memosClient { return &memosClient{outbound.NewClient(memosTimeout)} }

func (c *memosClient) server(url, key string) memosServer { return memosServer{c.http, url, key} }

type memosServer struct {
	client *http.Client
	url    string
	key    string
}

type statusError int

// The text is shown to the user.
var errNotMemos = errors.New("The server did not return a Memos API response")

func (e statusError) Error() string { return "Memos API error: " + strconv.Itoa(int(e)) }

func (s memosServer) send(ctx context.Context, method, path string, query url.Values, body, answer any) error {
	address := strings.TrimRight(s.url, "/") + path + "/memos"
	if len(query) > 0 {
		address += "?" + query.Encode()
	}
	var content io.Reader
	if body != nil {
		text, err := json.Marshal(body)
		if err != nil {
			return err
		}
		content = bytes.NewReader(text)
	}
	r, err := http.NewRequestWithContext(ctx, method, address, content)
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+s.key)
	r.Header.Set("Accept", "application/json")
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	response, err := s.client.Do(r)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode/100 != 2 {
		return statusError(response.StatusCode)
	}
	if err := json.UnmarshalRead(io.LimitReader(response.Body, maxMemosPage), answer); err != nil {
		return errNotMemos
	}
	return nil
}

func (s memosServer) page(ctx context.Context, path string, size int, token, filter string) (*memoPage, error) {
	query := url.Values{"pageSize": {strconv.Itoa(size)}, "orderBy": {"create_time desc"}}
	if token != "" {
		query.Set("pageToken", token)
	}
	if filter != "" {
		query.Set("filter", filter)
	}
	var page memoPage
	return &page, s.send(ctx, http.MethodGet, path, query, nil, &page)
}

// first loads the first page and finds out where the API of this version of Memos is.
func (s memosServer) first(ctx context.Context, size int, filter string) (*memoPage, string, error) {
	if err := outbound.Check(ctx, s.url); err != nil {
		return nil, "", err
	}
	const current, old = "/api", "/api/v1"
	page, err := s.page(ctx, current, size, "", filter)
	if status, ok := errors.AsType[statusError](err); ok && (status == http.StatusNotFound || status == http.StatusGone) {
		page, err = s.page(ctx, old, size, "", filter)
		return page, old, err
	}
	return page, current, err
}

func (s memosServer) test(ctx context.Context) (*memoPage, error) {
	page, _, err := s.first(ctx, 1, "")
	return page, err
}

// search returns the latest notes of a period, at most limit.
func (s memosServer) search(ctx context.Context, from, to time.Time, tags []string, limit int) ([]memo, error) {
	filter, size := memosFilter(from, to, tags), max(1, min(memosPageSize, limit))
	page, path, err := s.first(ctx, size, filter)
	if err != nil {
		return nil, err
	}
	all := page.Memos
	for n := 0; page.NextPageToken != "" && len(all) < limit && n < memosMaxPages; n++ {
		if page, err = s.page(ctx, path, size, page.NextPageToken, filter); err != nil {
			return nil, err
		}
		if len(page.Memos) == 0 {
			break
		}
		all = append(all, page.Memos...)
	}
	return all[:min(len(all), limit)], nil
}

// create saves a memo. It is sent once only, because sending it again could save it twice.
func (s memosServer) create(ctx context.Context, m *memo) (*memo, error) {
	_, path, err := s.first(ctx, 1, "")
	if err != nil {
		return nil, err
	}
	var created memo
	return &created, s.send(ctx, http.MethodPost, path, nil, m, &created)
}

var escaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`)

// memosFilter is an expression in the language of Memos.
func memosFilter(from, to time.Time, tags []string) string {
	filter := fmt.Sprintf("created_ts >= timestamp(%d) && created_ts <= timestamp(%d)", from.Unix(), to.Unix())
	var wanted []string
	for _, tag := range tags {
		wanted = append(wanted, `"`+escaper.Replace(tag)+`" in tags`)
	}
	if len(wanted) == 0 {
		return filter
	}
	return filter + " && (" + strings.Join(wanted, " || ") + ")"
}
