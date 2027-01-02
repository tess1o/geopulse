// Package poi finds sights near a place, with photos: from Wikidata and Wikimedia Commons. What was found is kept, because these servers are slow and should not be
// asked twice. Nothing about the user is stored or sent, only the area.
package poi

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

type Service struct {
	db       *pg.Pool
	settings *settings.Store
	hosts    []string // from which photos may be loaded
	loader   *loader
}

func NewService(db *pg.Pool, values *settings.Store) *Service {
	return &Service{db, values, []string{"upload.wikimedia.org", "thumb.wikimedia.org", "commons.wikimedia.org"}, newLoader()}
}

// options are the settings of the administrator at one moment.
type options struct{ settings.Values }

func (o options) wikidata() string {
	return cmp.Or(strings.TrimSpace(o.String("poi.wikidata.endpoint")), "https://query.wikidata.org")
}

func (o options) commons() string {
	return cmp.Or(strings.TrimSpace(o.String("poi.commons.endpoint")), "https://commons.wikimedia.org")
}

func (o options) userAgent() string {
	return cmp.Or(strings.TrimSpace(o.String("poi.user-agent")), "GeoPulse (+https://github.com/tess1o/geopulse)")
}

func (o options) width() int { return o.Int("poi.commons.thumb-width") }
func (o options) most() int  { return o.Int("poi.max-results") }

func (o options) days(key string) time.Duration { return time.Duration(o.Int(key)) * 24 * time.Hour }

var languageTag = regexp.MustCompile(`^[A-Za-z-]{2,12}$`)

// language becomes a part of a query, so nothing else than a language may be in it.
func (o options) language() string {
	if language := o.String("poi.language"); languageTag.MatchString(language) {
		return language
	}
	return "en"
}

func (s *Service) options(ctx context.Context) (options, error) {
	v, err := s.settings.Get(ctx)
	return options{v}, err
}

type area struct{ south, north, west, east float64 }

func around(lat, lon float64, meters int) area {
	const degree = 111_320.0 // meters
	dLat, dLon := float64(meters)/degree, 180.0
	if cos := math.Cos(lat * math.Pi / 180); math.Abs(cos) >= 1e-6 {
		dLon = float64(meters) / (degree * cos)
	}
	return area{max(-90, lat-dLat), min(90, lat+dLat), max(-180, lon-dLon), min(180, lon+dLon)}
}

// key is the same for areas that are only a few meters apart. It does not tell where the area is.
func (a area) key() string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%.3f,%.3f,%.3f,%.3f", a.south, a.north, a.west, a.east))
	return hex.EncodeToString(sum[:])
}

// Place is a sight with what the licence of its photo wants to be shown.
//
//openapi:schema PoiDto
type Place struct {
	ID            int64   `json:"id"`
	ExternalID    string  `json:"externalId"`
	Name          string  `json:"name"`
	Description   *string `json:"description"`
	Latitude      float64 `json:"latitude"`
	Longitude     float64 `json:"longitude"`
	ImageURL      *string `json:"imageUrl" db:"-"`
	Author        *string `json:"imageAuthor" db:"-"`
	License       *string `json:"imageLicense" db:"-"`
	LicenseURL    *string `json:"imageLicenseUrl" db:"-"`
	ImageFilePage *string `json:"imageFilePageUrl" db:"-"`

	ImageFile *string `json:"-"`
}

// Search returns the sights in a circle, the nearest first, and whether they were known already.
func (s *Service) Search(ctx context.Context, lat, lon float64, meters int, limit *int) (places []Place, cached bool, err error) {
	o, err := s.options(ctx)
	if err != nil || !o.Bool("poi.enabled") {
		return []Place{}, true, err
	}
	meters = min(max(meters, 500), 50_000)
	most := o.most()
	if limit != nil {
		most = min(max(*limit, 1), 60)
	}
	a := around(lat, lon, meters)
	if cached, err = (store{s.db}).known(ctx, a.key()); err != nil {
		return nil, false, err
	}
	if !cached {
		found, err := o.search(ctx, a)
		if err != nil {
			slog.Warn("sights cannot be looked up", "error", err)
			return nil, false, &problem.Error{Status: 503, Code: "POI_UNAVAILABLE", Detail: "Could not reach the place database"}
		}
		if err := s.keep(ctx, o, a, found); err != nil {
			return nil, false, err
		}
	}
	if places, err = (store{s.db}).near(ctx, a, lat, lon, meters, most); err != nil {
		return nil, false, err
	}
	s.addPhotos(ctx, o, places)
	return places, cached, nil
}

func (s *Service) keep(ctx context.Context, o options, a area, found []candidate) error {
	until := time.Now().Add(o.days("poi.cache.ttl-days"))
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		for _, c := range found {
			if err := (store{tx}).savePlace(ctx, &c, until); err != nil {
				return err
			}
		}
		return store{tx}.saveArea(ctx, a.key(), len(found), until)
	})
}

// addPhotos leaves out photos whose licence is not known. Without an answer the places are shown without photos.
func (s *Service) addPhotos(ctx context.Context, o options, places []Place) {
	var files []string
	for _, p := range places {
		if p.ImageFile != nil {
			files = append(files, *p.ImageFile)
		}
	}
	photos := o.photos(ctx, files)
	for i := range places {
		p := &places[i]
		if p.ImageFile == nil {
			continue
		}
		if photo, ok := photos[*p.ImageFile]; ok {
			p.ImageURL = new(fmt.Sprintf("/poi/images/%d/thumbnail", p.ID))
			p.Author, p.License, p.LicenseURL, p.ImageFilePage = optional(photo.author), &photo.license, optional(photo.licenseURL), optional(photo.page)
		}
	}
}

func optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

// Thumbnail returns the photo of a place, or nil when there is none that may be shown.
func (s *Service) Thumbnail(ctx context.Context, id int64) (*Image, error) {
	file, err := store{s.db}.imageFile(ctx, id)
	if err != nil || file == "" {
		return nil, err
	}
	o, err := s.options(ctx)
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("%s@%d", file, o.width())
	if i, err := (store{s.db}).image(ctx, key); err != nil || i != nil {
		return i, err
	}
	photo, ok := o.photos(ctx, []string{file})[file]
	if !ok {
		return nil, nil
	}
	i, err := s.download(ctx, o, photo)
	if err != nil {
		slog.Warn("photo of a sight not loaded", "file", file, "error", err)
		return nil, nil
	}
	return i, store{s.db}.saveImage(ctx, key, file, photo.url, i, time.Now().Add(o.days("poi.cache.image-ttl-days")))
}

// DeleteOld removes what has to be looked up again anyway.
func (s *Service) DeleteOld(ctx context.Context) error { return store{s.db}.deleteOld(ctx) }
