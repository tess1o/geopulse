// Package gps has the recorded GPS points: shows them on the map and in a table, and lets users correct them.
package gps

import (
	"context"
	"encoding/json/jsontext"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/geonames"
	"github.com/tess1o/geopulse/backend-go/internal/gpssource"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

// Water finds out whether points that were moved are on water, for users with boat trips.
type Water interface {
	AddPoints(ctx context.Context, tx pg.DB, userID uuid.UUID, times []time.Time) error
}

// Coverage makes the map of explored places again after a change. It returns false when the user does not have it.
type Coverage interface {
	PointsChanged(ctx context.Context, userID uuid.UUID) (bool, error)
}

type Service struct {
	db       *pg.Pool
	configs  *timelineconfig.Store
	timeline *generation.Service
	jobs     *generation.Runner
	zones    *geonames.Zones
	water    Water
	coverage Coverage
}

func NewService(db *pg.Pool, configs *timelineconfig.Store, timeline *generation.Service, jobs *generation.Runner, zones *geonames.Zones, water Water, coverage Coverage) *Service {
	return &Service{db, configs, timeline, jobs, zones, water, coverage}
}

// PathPoint is a point of the line on the map. A range can have many thousands, so it holds no pointers for numbers.
//
//openapi:schema GpsPointPathPointDTO
type PathPoint struct {
	ID                    int64            `json:"id"`
	Longitude             float64          `json:"longitude"`
	Latitude              float64          `json:"latitude"`
	Timestamp             time.Time        `json:"timestamp"`
	Accuracy              pg.Float         `json:"accuracy"`
	Altitude              pg.Float         `json:"altitude"`
	Velocity              pg.Float         `json:"velocity"`
	UserID                uuid.UUID        `json:"userId" db:"-"`
	SourceType            *string          `json:"sourceType"`
	Telemetry             jsontext.Value   `json:"-"`
	TelemetryGpsData      []TelemetryValue `json:"telemetryGpsData,omitzero" db:"-"`
	TelemetryCurrentPopup []TelemetryValue `json:"telemetryCurrentPopup,omitzero" db:"-"`
}

//openapi:schema GpsPointPathDTO
type Path struct {
	UserID     uuid.UUID     `json:"userId"`
	Points     []PathPoint   `json:"points"`
	PointCount int           `json:"pointCount"`
	Segments   [][]PathPoint `json:"segments"`
}

// Path returns the line of a period, without the points that are too inaccurate for the timeline.
func (s *Service) Path(ctx context.Context, userID uuid.UUID, from, to time.Time, simplified bool) (*Path, error) {
	cfg, err := s.configs.ForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	points, err := store{s.db}.path(ctx, userID, from, to, cfg.MaxAccuracy())
	if err != nil {
		return nil, err
	}
	if simplified && cfg.PathSimplificationEnabled {
		spans, err := store{s.db}.spans(ctx, userID, from, to)
		if err != nil {
			return nil, err
		}
		points = simplify(points, spans, &cfg)
	}
	if err := s.describe(ctx, userID, points); err != nil {
		return nil, err
	}
	gap := cfg.DataGapThresholdSeconds
	if gap <= 0 {
		gap = 10800
	}
	return &Path{userID, points, len(points), splitAtGaps(points, time.Duration(gap)*time.Second)}, nil
}

// WholePath returns the line of a planned trip: with all points, also inaccurate ones, and in one piece.
func (s *Service) WholePath(ctx context.Context, userID uuid.UUID, from, to time.Time) (*Path, error) {
	cfg, err := s.configs.ForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	points, err := store{s.db}.path(ctx, userID, from, to, nil)
	if err != nil {
		return nil, err
	}
	points = simplify(points, nil, &cfg)
	if err := s.describe(ctx, userID, points); err != nil {
		return nil, err
	}
	return &Path{UserID: userID, Points: points, PointCount: len(points)}, nil
}

// Interval includes both ends.
type Interval struct{ Start, End time.Time }

// Legs returns a simplified line for each interval, from about most points at the most, without their telemetry.
func (s *Service) Legs(ctx context.Context, userID uuid.UUID, intervals []Interval, most int) ([][]PathPoint, error) {
	cfg, err := s.configs.ForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	legs, err := store{s.db}.legs(ctx, userID, intervals, cfg.MaxAccuracy(), most)
	for i := range legs {
		legs[i] = simplify(legs[i], nil, &cfg)
	}
	return legs, err
}

// describe adds the other values of the trackers to points.
func (s *Service) describe(ctx context.Context, userID uuid.UUID, points []PathPoint) (err error) {
	telemetry := s.renderer(userID)
	for i := range points {
		p := &points[i]
		p.UserID = userID
		if p.TelemetryGpsData, p.TelemetryCurrentPopup, err = telemetry(ctx, p.SourceType, p.Telemetry); err != nil {
			return err
		}
	}
	return nil
}

// splitAtGaps returns parts of points, without copying them, that have no longer pause than gap.
func splitAtGaps(points []PathPoint, gap time.Duration) [][]PathPoint {
	var segments [][]PathPoint
	start := 0
	for i := 1; i < len(points); i++ {
		if points[i].Timestamp.Sub(points[i-1].Timestamp).Truncate(time.Second) > gap {
			segments = append(segments, points[start:i])
			start = i
		}
	}
	if len(points) > 0 {
		segments = append(segments, points[start:])
	}
	return segments
}

// Point is a point in the table.
//
//openapi:schema GpsPointDTO
type Point struct {
	ID                    int64            `json:"id"`
	Timestamp             time.Time        `json:"timestamp"`
	Coordinates           Coordinates      `json:"coordinates" db:"-"`
	Latitude              float64          `json:"-"`
	Longitude             float64          `json:"-"`
	Accuracy              pg.Float         `json:"accuracy"`
	Battery               pg.Float         `json:"battery"`
	Velocity              pg.Float         `json:"velocity"` // km/h
	Altitude              pg.Float         `json:"altitude"`
	SourceType            *string          `json:"sourceType"`
	Telemetry             jsontext.Value   `json:"-"`
	TelemetryGpsData      []TelemetryValue `json:"telemetryGpsData,omitzero" db:"-"`
	TelemetryCurrentPopup []TelemetryValue `json:"telemetryCurrentPopup,omitzero" db:"-"`
	LocationTimezone      *geonames.Zone   `json:"locationTimezone,omitzero" db:"-"`
}

//openapi:schema CoordinatesDTO
type Coordinates struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

func (s *Service) complete(ctx context.Context, userID uuid.UUID, points []Point) (err error) {
	telemetry := s.renderer(userID)
	for i := range points {
		p := &points[i]
		p.Coordinates = Coordinates{p.Latitude, p.Longitude}
		if p.TelemetryGpsData, p.TelemetryCurrentPopup, err = telemetry(ctx, p.SourceType, p.Telemetry); err != nil {
			return err
		}
	}
	return nil
}

// renderer returns a function that makes texts of the other values of points. What the user wants to see is only read when
// there are such values.
func (s *Service) renderer(userID uuid.UUID) func(ctx context.Context, sourceType *string, stored []byte) (gpsData, popup []TelemetryValue, err error) {
	var fields map[gpssource.Type][]gpssource.Field
	return func(ctx context.Context, sourceType *string, stored []byte) (gpsData, popup []TelemetryValue, err error) {
		if len(stored) == 0 || sourceType == nil {
			return nil, nil, nil
		}
		if fields == nil {
			if fields, err = gpssource.Fields(ctx, s.db, userID); err != nil {
				return nil, nil, err
			}
		}
		gpsData, popup = render(fields[gpssource.Type(*sourceType)], stored)
		return gpsData, popup, nil
	}
}

// Latest returns nil when there are no points.
func (s *Service) Latest(ctx context.Context, userID uuid.UUID) (*Point, error) {
	points, err := store{s.db}.latest(ctx, userID)
	if err != nil || len(points) == 0 {
		return nil, err
	}
	return &points[0], s.complete(ctx, userID, points)
}

func (s *Service) Page(ctx context.Context, userID uuid.UUID, f Filter, o Order, page, size int, includeZones bool) (points []Point, total int64, err error) {
	if points, total, err = (store{s.db}).page(ctx, userID, f, o, page, size); err != nil {
		return nil, 0, err
	}
	if includeZones && s.zones.Enabled() {
		lats, lons := make([]float64, len(points)), make([]float64, len(points))
		for i, p := range points {
			lats[i], lons[i] = p.Latitude, p.Longitude
		}
		zones, err := s.zones.At(ctx, lats, lons)
		if err != nil {
			return nil, 0, err
		}
		for i := range points {
			points[i].LocationTimezone = zones[i]
		}
	}
	return points, total, s.complete(ctx, userID, points)
}

// Place is where a point is.
//
//openapi:schema RawGpsPointLocationDTO
type Place struct {
	LocationName     string         `json:"locationName"`
	SourceType       string         `json:"sourceType"` // favorite, geocoding or unknown
	FavoriteID       *int64         `json:"favoriteId"`
	GeocodingID      *int64         `json:"geocodingId"`
	AnchorLatitude   *float64       `json:"anchorLatitude"` // of a favorite point
	AnchorLongitude  *float64       `json:"anchorLongitude"`
	LocationTimezone *geonames.Zone `json:"locationTimezone,omitzero"`
}

func (s *Service) Place(ctx context.Context, userID uuid.UUID, id int64, includeZone bool) (*Place, error) {
	points, err := owned(ctx, s.db, userID, []int64{id})
	if err != nil {
		return nil, err
	}
	p := points[0]
	found, err := s.timeline.PlaceOf(ctx, userID, p.Latitude, p.Longitude, p.Timestamp)
	if err != nil {
		return nil, err
	}
	place := &Place{LocationName: found.Name, SourceType: "unknown"}
	switch {
	case found.FavoriteID != 0:
		place.SourceType, place.FavoriteID = "favorite", &found.FavoriteID
		place.AnchorLatitude, place.AnchorLongitude, err = s.timeline.FavoritePoint(ctx, found.FavoriteID)
	case found.GeocodingID != 0:
		place.SourceType, place.GeocodingID = "geocoding", &found.GeocodingID
	}
	if err == nil && includeZone {
		zones, err := s.zones.At(ctx, []float64{p.Latitude}, []float64{p.Longitude})
		if err != nil {
			return nil, err
		}
		place.LocationTimezone = zones[0]
	}
	return place, err
}

// owned returns points of a user. It fails when one does not exist or belongs to somebody else.
func owned(ctx context.Context, db pg.DB, userID uuid.UUID, ids []int64) ([]ownedPoint, error) {
	points, err := store{db}.byIDs(ctx, ids)
	switch {
	case err != nil:
		return nil, err
	case len(points) != len(ids):
		return nil, problem.NotFound("GPS_POINT_NOT_FOUND", "GPS point not found")
	}
	return points, checkOwner(points, userID)
}

func checkOwner(points []ownedPoint, userID uuid.UUID) error {
	for _, p := range points {
		if p.UserID != userID {
			return problem.Forbidden("GPS_POINT_ACCESS_DENIED", "Access denied")
		}
	}
	return nil
}
