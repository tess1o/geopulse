// Package ingest receives GPS points from trackers, over HTTP and MQTT.
package ingest

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"log/slog"
	"sync"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/geofence"
	"github.com/tess1o/geopulse/backend-go/internal/metrics"
	"github.com/tess1o/geopulse/backend-go/internal/password"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
)

// Places are the favorites of a user. OwnTracks can name the place it is at.
type Places interface {
	NamePlace(ctx context.Context, userID uuid.UUID, name string, lat, lon float64) error
}

// Labels are named periods. OwnTracks records one while the user has set a tag.
type Labels interface {
	// Record begins a label, or ends the current one when name is empty.
	Record(ctx context.Context, userID uuid.UUID, name string, at time.Time) error
}

// Water finds out whether new points are on water, for users with boat trips.
type Water interface {
	AddPoints(ctx context.Context, tx pg.DB, userID uuid.UUID, times []time.Time) error
}

// Geofences tell users who enters or leaves an area.
type Geofences interface {
	Watch(ctx context.Context, tx pg.DB, userID uuid.UUID, points []geofence.Point)
}

type Service struct {
	db      *pg.Pool
	cfg     *config.Config
	cipher  *secret.Cipher
	ready   func(context.Context) error // see WaitFor
	places  Places
	labels  Labels
	water   Water
	fences  Geofences
	metrics *metrics.Registry

	// verified remembers passwords that were correct. A tracker sends its password with every point, and checking one
	// takes a quarter of a second of CPU. Only a keyed hash is kept, and the key exists only in memory.
	verified sync.Map // source ID → keyed hash, 32 bytes
	key      [32]byte
}

func NewService(db *pg.Pool, cfg *config.Config, cipher *secret.Cipher, places Places, labels Labels, water Water, fences Geofences) *Service {
	s := &Service{db: db, cfg: cfg, cipher: cipher, places: places, labels: labels, water: water, fences: fences}
	rand.Read(s.key[:])
	return s
}

// Measure lets this package count and measure its work.
func (s *Service) Measure(m *metrics.Registry) { s.metrics = m }

// Source is a tracker a user has set up, with what they want to filter out.
type Source struct {
	ID                                 uuid.UUID // zero for the app, which needs no settings
	UserID                             uuid.UUID
	Type                               string // OWNTRACKS, ...
	Active                             bool
	PasswordHash                       string
	DeviceID                           *string // only points of this device; for Traccar
	FilterInaccurateData               bool
	MaxAllowedAccuracy                 *int
	MaxAllowedSpeed                    *int
	EnableDuplicateDetection           bool
	DuplicateDetectionThresholdMinutes *int
	PayloadEncryptionSecretEncrypted   *string
	PayloadEncryptionSecretKeyID       *string
}

// app is the source of points the mobile app sends with the session of its user.
func (s *Service) app(userID uuid.UUID) *Source {
	f := &s.cfg.GPSFilter
	return &Source{UserID: userID, Type: "MOBILE_APP", Active: true, FilterInaccurateData: f.Inaccurate, MaxAllowedAccuracy: &f.MaxAccuracy,
		MaxAllowedSpeed: &f.MaxSpeed, EnableDuplicateDetection: f.Duplicates, DuplicateDetectionThresholdMinutes: &f.DuplicateMinutes}
}

// byPassword returns nil when the credentials are wrong.
func (s *Service) byPassword(ctx context.Context, sourceType, username, text string) (*Source, error) {
	src, err := store{s.db}.byUsername(ctx, sourceType, username)
	if err != nil || src == nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, s.key[:])
	mac.Write([]byte(src.PasswordHash + "\x00" + text))
	proof := mac.Sum(nil)
	if known, ok := s.verified.Load(src.ID); ok && hmac.Equal(proof, known.([]byte)) {
		return src, nil
	}
	ok, err := password.Matches(ctx, text, src.PasswordHash)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, store{s.db}.recordRefused(ctx, src.ID)
	}
	s.verified.Store(src.ID, proof)
	return src, nil
}

// receive stores points of a source, those that are new and not filtered out, and asks for the timeline to be updated.
func (s *Service) receive(ctx context.Context, src *Source, points ...Point) (sum Summary, err error) {
	began := time.Now()
	err = pg.InTx(ctx, s.db, func(tx pg.DB) error {
		sum = Summary{}
		var saved []time.Time
		var watched []geofence.Point
		for i := range points {
			rejected, err := s.save(ctx, store{tx}, src, &points[i])
			if err != nil {
				return err
			}
			sum.count(&points[i], rejected)
			if rejected == nil {
				saved = append(saved, points[i].Time)
				watched = append(watched, geofence.Point{ID: points[i].id, Time: points[i].Time, Lat: geo.Round(points[i].Lat), Lon: geo.Round(points[i].Lon)})
			}
		}
		if sum.Saved == 0 {
			return nil
		}
		stage := s.metrics.Start()
		err := s.water.AddPoints(ctx, tx, src.UserID, saved)
		s.stage(stage, src.Type, "boat_enrichment", metrics.Result(err))
		if err != nil {
			return err
		}
		stage = s.metrics.Start()
		s.fences.Watch(ctx, tx, src.UserID, watched)
		s.stage(stage, src.Type, "geofence", "success")
		return generation.Request(ctx, tx, src.UserID, sum.first)
	})
	s.metrics.Since("geopulse_gps_ingest_duration_seconds", began, "component", "gps", "source", src.Type, "result", metrics.Result(err))
	if err != nil {
		return sum, err
	}
	for result, n := range map[string]int{"saved": sum.Saved, "duplicate": sum.Duplicate, "filtered": sum.Filtered} {
		s.metrics.Add("geopulse_gps_ingest_points_total", int64(n), "component", "gps", "source", src.Type, "transport", "service", "result", result)
	}
	slog.Info("points received", "source", src.Type, "accepted", sum.Accepted, "saved", sum.Saved, "duplicate", sum.Duplicate, "filtered", sum.Filtered,
		"took", time.Since(began).Round(time.Millisecond))
	if src.ID != (uuid.UUID{}) {
		// The points are stored, so the tracker must not send them again because of this.
		if err := (store{s.db}).recordReceived(ctx, src.ID, &sum); err != nil {
			slog.Warn("cannot record the status of a GPS source", "source", src.ID, "error", err)
		}
	}
	return sum, nil
}

func (s *Service) stage(start time.Time, source, stage, result string) {
	s.metrics.Since("geopulse_gps_ingest_stage_duration_seconds", start, "component", "gps", "source", source, "stage", stage, "result", result)
}

// save returns why a point was not stored, or nil.
func (s *Service) save(ctx context.Context, st store, src *Source, p *Point) (*rejection, error) {
	if p.Invalid {
		return unusable, nil
	}
	var known bool
	var err error
	stage := s.metrics.Start()
	lookup := "exact_duplicate_lookup"
	switch {
	case src.EnableDuplicateDetection:
		lookup = "duplicate_detection"
		minutes := s.cfg.GPSFilter.UsualMinutes
		if src.DuplicateDetectionThresholdMinutes != nil {
			minutes = *src.DuplicateDetectionThresholdMinutes
		}
		if minutes > 0 {
			known, err = st.hasNear(ctx, src, p, minutes)
		}
	case src.Type != "OWNTRACKS" && src.Type != "GPSLOGGER":
		known, err = st.hasAt(ctx, src, p.Time)
	default:
		lookup = ""
	}
	if lookup != "" {
		result := metrics.Result(err)
		if known {
			result = "duplicate"
		}
		s.stage(stage, src.Type, lookup, result)
	}
	if err != nil {
		return nil, err
	}
	if known {
		return duplicate, nil
	}
	stage = s.metrics.Start()
	if r := src.reject(p, s.cfg.GPSFilter.NegativeAccuracy); r != nil {
		s.stage(stage, src.Type, "filter", "filtered")
		return r, nil
	}
	s.stage(stage, src.Type, "filter", "success")
	stage = s.metrics.Start()
	p.id, err = st.insert(ctx, src, p)
	s.stage(stage, src.Type, "persist", metrics.Result(err))
	if err == nil && p.id == 0 {
		return duplicate, nil
	}
	return nil, err
}
