// Package immich finds photos on the Immich servers of users.
package immich

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/remember"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

// Cities names the city and country a position is near to, as Immich does. Both are "" when none is near enough.
type Cities interface {
	NearestCity(ctx context.Context, lat, lon, within float64) (city, country string, err error)
}

type Service struct {
	db          *pg.Pool
	client      *client
	files       *client
	cities      Cities
	configs     *timelineconfig.Store
	maxDistance float64
	found       *remember.Cache[searched, Photos]
	previews    *remember.Cache[previewed, Sample]
}

func NewService(db *pg.Pool, cfg config.Immich, cities Cities, configs *timelineconfig.Store) *Service {
	return &Service{db: db, client: newClient(cfg.SearchTimeout), files: newClient(cfg.FileTimeout), cities: cities, configs: configs, maxDistance: cfg.MaxDistance,
		found: remember.New[searched, Photos](cfg.CacheTTL, cfg.CacheEntries), previews: remember.New[previewed, Sample](cfg.CacheTTL, maxPreviews)}
}

type preferences struct {
	ServerURL string    `json:"serverUrl,omitzero"`
	APIKey    string    `json:"apiKey,omitzero"`
	Enabled   bool      `json:"enabled"`
	Revision  uuid.UUID `json:"revision,omitzero"` // another one after each change
}

// Library is the Immich server a user has connected.
type Library struct {
	service  *Service
	server   server
	files    server
	UserID   uuid.UUID
	Revision uuid.UUID // of the connection; answers of another one do not count any more
}

// Library returns nil when the user has no server, or has switched it off.
func (s *Service) Library(ctx context.Context, userID uuid.UUID) (*Library, error) {
	p, err := store{s.db}.preferences(ctx, userID)
	if err != nil || p == nil || !p.Enabled || strings.TrimSpace(p.ServerURL) == "" || strings.TrimSpace(p.APIKey) == "" {
		return nil, err
	}
	return &Library{service: s, server: s.client.server(p.ServerURL, p.APIKey), files: s.files.server(p.ServerURL, p.APIKey), UserID: userID, Revision: p.Revision}, nil
}

// Owner is the user's ID at Immich. Searches also return photos of others who share theirs.
func (l *Library) Owner(ctx context.Context) (string, error) { return l.server.me(ctx) }

// Query says which photos are wanted.
type Query struct {
	From, To time.Time
	Near     *Position
	Radius   *float64 // meters around Near; without it, the photos of the city there
	City     string
	Country  string
	AlbumID  *string
	Owner    string // or "" for photos of others too
}

type Position struct{ Lat, Lon float64 }

type searched struct {
	userID, revision uuid.UUID
	from, to         time.Time
	near             Position
	radius           float64 // -1 for none
	city, country    string
	album, owner     string
}

const image = "IMAGE"

// Find returns the photos of a query, the latest first. If ctx ends, the answer is still remembered when it comes.
func (l *Library) Find(ctx context.Context, q Query) (Photos, error) {
	city, country := l.service.placeNames(ctx, q)
	key := searched{userID: l.UserID, revision: l.Revision, from: q.From.UTC(), to: q.To.UTC(), radius: -1, city: city, country: country, owner: q.Owner}
	ask := question{TakenAfter: instant(q.From), TakenBefore: instant(q.To), Type: image, City: city, Country: country, WithExif: true}
	if q.Near != nil && q.Radius != nil {
		key.near, key.radius = *q.Near, *q.Radius
	}
	if q.AlbumID != nil { // also a blank one, which finds nothing
		ask.AlbumIDs = []string{strings.TrimSpace(*q.AlbumID)}
		key.album = "album " + ask.AlbumIDs[0]
	}
	return l.service.found.Get(ctx, key, func(detached context.Context) (Photos, bool, error) {
		assets, complete, err := l.server.all(detached, ctx, ask)
		return Photos{latestFirst(chosen(assets, q)), !complete}, complete, err
	})
}

// Owned returns the photos of one owner that were taken in a period.
func (l *Library) Owned(ctx context.Context, owner string, from, to time.Time) (Photos, error) {
	return l.Find(ctx, Query{From: from, To: to, Owner: owner})
}

// placeNames are what Immich calls the place of a query, which may have another name here.
func (s *Service) placeNames(ctx context.Context, q Query) (city, country string) {
	city, country = strings.TrimSpace(q.City), strings.TrimSpace(q.Country)
	if q.Near == nil {
		return city, country
	}
	nearCity, nearCountry, err := s.cities.NearestCity(ctx, q.Near.Lat, q.Near.Lon, s.maxDistance)
	switch {
	case err != nil:
		slog.Warn("no city found for a search of photos", "error", err)
	case city == "" && country != "": // only the country is wanted
		if nearCountry != "" {
			country = nearCountry
		}
	case nearCity != "" || nearCountry != "":
		return nearCity, nearCountry
	}
	return city, country
}

// Smart returns a page of the photos that show what text says, the best first. Without a period it searches all of them.
func (l *Library) Smart(ctx context.Context, owner, text string, from, to time.Time, page, size int) (photos []Photo, more bool, err error) {
	q := question{Query: text, Type: image, WithExif: true, Page: page, Size: size}
	if !from.IsZero() {
		q.TakenAfter, q.TakenBefore = instant(from), instant(to)
	}
	p, err := l.server.smart(ctx, q)
	if err != nil {
		return nil, false, err
	}
	return chosen(p.Items, Query{Owner: owner}), p.NextPage != nil && len(p.Items) > 0, nil
}

func instant(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

const (
	previewPage    = 50
	previewPhotos  = 6
	maxPreviews    = 500
	previewTimeout = 4 * time.Second
)

type previewed struct {
	userID, revision uuid.UUID
	from, to         time.Time
	count            int
}

// Sample has some photos of a period, spread over it.
type Sample struct {
	Photos   []Photo
	Looked   int  // at so many photos
	Complete bool // that were all of them
}

// Preview looks at one small page of photos only, so that a long period does not take longer than a short one. It returns none when Immich is slow or fails.
func (s *Service) Preview(ctx context.Context, userID uuid.UUID, from, to time.Time, count int) Sample {
	none := Sample{Complete: true}
	l, err := s.Library(ctx, userID)
	if err != nil || l == nil {
		return none
	}
	count = min(previewPhotos, max(1, count))
	ctx, stop := context.WithTimeout(ctx, previewTimeout)
	defer stop()
	sample, err := s.previews.Get(ctx, previewed{userID, l.Revision, from.UTC(), to.UTC(), count}, func(ctx context.Context) (Sample, bool, error) {
		p, err := l.server.search(ctx, "/api/search/metadata", question{TakenAfter: instant(from), TakenBefore: instant(to), Type: image, Page: 1, Size: previewPage})
		if err != nil {
			return none, false, err
		}
		photos := oldestFirst(chosen(p.Items, Query{}))
		return Sample{spread(photos, count), len(photos), p.NextPage == nil}, true, nil
	})
	if err != nil {
		slog.Debug("no preview of photos", "user", userID, "error", err)
		return none
	}
	return sample
}

// Albums returns none without a server.
func (s *Service) Albums(ctx context.Context, userID uuid.UUID) ([]Album, error) {
	l, err := s.Library(ctx, userID)
	if err != nil || l == nil {
		return []Album{}, err
	}
	albums, err := l.server.albums(ctx)
	return albums, failed(err)
}

// failed is what users see when their server does not answer. The reason is only logged.
func failed(err error) error {
	if err == nil {
		return nil
	}
	slog.Warn("Immich failed", "error", err)
	return problem.BadGateway("BAD_GATEWAY", "The Immich server does not answer as it should")
}

// Search returns the photos of a query, or none without a server.
func (s *Service) Search(ctx context.Context, userID uuid.UUID, q Query) (Photos, error) {
	l, err := s.Library(ctx, userID)
	if err != nil || l == nil {
		return Photos{List: []Photo{}}, err
	}
	photos, err := l.Find(ctx, q)
	return photos, failed(err)
}

// Open returns the file of a photo.
func (s *Service) Open(ctx context.Context, userID uuid.UUID, id string, v Variant) (io.ReadCloser, error) {
	l, err := s.Library(ctx, userID)
	if err != nil {
		return nil, err
	}
	if l != nil {
		file, err := l.files.photo(ctx, id, v)
		if err == nil {
			return file, nil
		}
		slog.Info("photo not loaded from Immich", "photo", id, "error", err)
	}
	return nil, problem.NotFound("IMMICH_PHOTO_NOT_FOUND", "Immich photo could not be retrieved").With(map[string]any{"photoId": id})
}
