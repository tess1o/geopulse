package immich

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/lenient"
	"github.com/tess1o/geopulse/backend-go/internal/outbound"
)

const (
	maxPages  = 1000
	maxAnswer = 64 << 20 // bytes
)

// asset is a photo on an Immich server.
type asset struct {
	ID        string     `json:"id"`
	OwnerID   string     `json:"ownerId"`
	FileName  *string    `json:"originalFileName"`
	Type      string     `json:"type"`
	CreatedAt *time.Time `json:"fileCreatedAt"`
	Width     *int       `json:"width"`
	Height    *int       `json:"height"`
	Favorite  *bool      `json:"isFavorite"`
	Archived  bool       `json:"isArchived"`
	Trashed   bool       `json:"isTrashed"`
	// Visibility is timeline, archive, hidden or locked. New versions of Immich have it instead of isArchived.
	Visibility string `json:"visibility"`
	Exif       *exif  `json:"exifInfo"`
}

type exif struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
	Width     *int     `json:"exifImageWidth"`
	Height    *int     `json:"exifImageHeight"`
	Rating    *int     `json:"rating"`
}

// Album is one of the user's. Searches for albums need Immich 1.135.
type Album struct {
	ID     string  `json:"id"`
	Name   *string `json:"albumName"`
	Assets *int    `json:"assetCount"`
}

// question is what both searches of Immich understand.
type question struct {
	Query       string `json:"query,omitzero"` // only for the smart search
	TakenAfter  string `json:"takenAfter,omitzero"`
	TakenBefore string `json:"takenBefore,omitzero"`
	Type        string `json:"type"`
	City        string `json:"city,omitzero"`
	Country     string `json:"country,omitzero"`
	// AlbumIDs has at most one: Immich looks for photos that are in every album of the list.
	AlbumIDs []string `json:"albumIds,omitzero"`
	Page     int      `json:"page,omitzero"`
	Size     int      `json:"size,omitzero"`
	WithExif bool     `json:"withExif"`
}

type page struct {
	Total    *int    `json:"total"`
	Count    *int    `json:"count"`
	Page     *int    `json:"page"`
	NextPage *string `json:"nextPage"` // a number, which some versions send as text
	Items    []asset `json:"items"`
}

// StatusError is an answer that is not 200. What the server wrote is never shown to users.
type StatusError int

func (e StatusError) Error() string { return "Immich API error: " + strconv.Itoa(int(e)) }

var errNotImmich = errors.New("the server did not answer like Immich")

type client struct {
	http    *http.Client
	timeout time.Duration
}

func (c *client) server(url, key string) server { return server{c, url, key} }

// server is an Immich server with the key of a user.
type server struct {
	client *client
	url    string
	key    string
}

// newClient waits so long for an answer. A file may take longer to arrive.
func newClient(timeout time.Duration) *client {
	c := outbound.NewClient(0)
	c.Transport.(*http.Transport).ResponseHeaderTimeout = timeout
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 10 || via[0].Method != http.MethodGet { // a search that becomes a GET would find something else
			return http.ErrUseLastResponse
		}
		return nil
	}
	return &client{c, timeout}
}

// send returns the body of an answer. Of the address the user has entered only the host counts, not a path.
func (s server) send(ctx context.Context, method, path string, body any) ([]byte, error) {
	ctx, stop := context.WithTimeout(ctx, s.client.timeout)
	defer stop()
	content, err := s.open(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	defer content.Close()
	return io.ReadAll(io.LimitReader(content, maxAnswer))
}

func (s server) open(ctx context.Context, method, path string, body any) (io.ReadCloser, error) {
	if err := outbound.Check(ctx, s.url); err != nil {
		return nil, err
	}
	base, err := url.Parse(s.url)
	if err != nil {
		return nil, err
	}
	var content io.Reader
	if body != nil {
		text, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		content = bytes.NewReader(text)
	}
	r, err := http.NewRequestWithContext(ctx, method, base.Scheme+"://"+base.Host+path, content)
	if err != nil {
		return nil, err
	}
	r.Header.Set("x-api-key", s.key)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	response, err := s.client.http.Do(r)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, StatusError(response.StatusCode)
	}
	return response.Body, nil
}

func (s server) search(ctx context.Context, path string, q question) (*page, error) {
	for _, album := range q.AlbumIDs {
		if !isID(album) {
			return nil, errAlbum
		}
	}
	text, err := s.send(ctx, http.MethodPost, path, q)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Assets *page `json:"assets"`
	}
	// Without a list the answer is broken. That does not mean that there are no photos.
	if err := lenient.Unmarshal(text, &answer); err != nil || answer.Assets == nil || answer.Assets.Items == nil {
		return nil, errNotImmich
	}
	return answer.Assets, nil
}

// smart finds photos by what is on them, the best first.
func (s server) smart(ctx context.Context, q question) (*page, error) {
	return s.search(ctx, "/api/search/smart", q)
}

// all finds photos by their data. It returns false when there are too many to load them all, and gives up between two pages when
// the one who asked does not wait any more.
func (s server) all(ctx, asker context.Context, q question) (found []asset, complete bool, err error) {
	for n := 0; ; n++ {
		p, err := s.search(ctx, "/api/search/metadata", q)
		if err != nil {
			return nil, false, err
		}
		if n > 0 && len(p.Items) == 0 {
			return found, true, nil
		}
		found = append(found, p.Items...)
		next, err := p.next(max(q.Page, 1), len(found))
		if err != nil || next == 0 {
			return found, true, err
		}
		if n == maxPages {
			return found, false, nil
		}
		if err := asker.Err(); err != nil {
			return nil, false, err
		}
		q.Page = next
		if q.Size == 0 && p.Count != nil {
			q.Size = *p.Count
		}
	}
}

// next is the number of the page after this one, or 0. Old versions of Immich only say how many photos there are.
func (p *page) next(asked, fetched int) (int, error) {
	if p.NextPage != nil {
		next, err := strconv.Atoi(*p.NextPage)
		if err != nil {
			return 0, errNotImmich
		}
		return next, nil
	}
	if p.Total == nil || fetched >= *p.Total {
		return 0, nil
	}
	if p.Page != nil {
		asked = *p.Page
	}
	return asked + 1, nil
}

// me is the ID of the user the key belongs to.
func (s server) me(ctx context.Context) (string, error) {
	text, err := s.send(ctx, http.MethodGet, "/api/users/me", nil)
	if err != nil {
		return "", err
	}
	var user struct {
		ID string `json:"id"`
	}
	if err := lenient.Unmarshal(text, &user); err != nil || user.ID == "" {
		return "", errNotImmich
	}
	return user.ID, nil
}

func (s server) albums(ctx context.Context) ([]Album, error) {
	text, err := s.send(ctx, http.MethodGet, "/api/albums", nil)
	if err != nil {
		return nil, err
	}
	albums := []Album{}
	if err := lenient.Unmarshal(text, &albums); err != nil {
		return nil, errNotImmich
	}
	return albums, nil
}

// Variant is a size of a photo.
type Variant string

const (
	Thumbnail Variant = "/thumbnail?size=thumbnail"
	Preview   Variant = "/thumbnail?size=preview"
	Original  Variant = "/original"
)

func (s server) photo(ctx context.Context, id string, v Variant) (io.ReadCloser, error) {
	if !isID(id) {
		return nil, errPhoto
	}
	return s.open(ctx, http.MethodGet, "/api/assets/"+id+string(v), nil)
}

var (
	errAlbum = errors.New("invalid Immich album ID")
	errPhoto = errors.New("invalid Immich asset ID")
)

var uuids = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// isID keeps everything else out of the addresses that are asked for.
func isID(id string) bool { return uuids.MatchString(id) }
