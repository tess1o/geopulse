package imports

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/correction"
	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/lenient"
)

// Before there were corrections, GeoPulse kept four kinds of changes in tables of their own. Old archives have them.

type splitOverride struct {
	Trip        *time.Time `json:"sourceTripTimestamp"`
	TripSeconds *int64     `json:"sourceTripDurationSeconds"`
	Movement    string     `json:"sourceTripMovementType"`
	Start       *time.Time `json:"stayStartTime"`
	End         *time.Time `json:"stayEndTime"`
	Latitude    *float64   `json:"stayLatitude"`
	Longitude   *float64   `json:"stayLongitude"`
	Name        *string    `json:"stayLocationName"`
	Custom      bool       `json:"stayLocationNameCustom"`
	FavoriteID  *int64     `json:"favoriteId"`
	GeocodingID *int64     `json:"geocodingId"`
	CreatedAt   *time.Time `json:"createdAt"`
}

type movementOverride struct {
	Trip      *time.Time `json:"sourceTripTimestamp"`
	Seconds   *int64     `json:"sourceTripDurationSeconds"`
	Movement  string     `json:"movementType"`
	CreatedAt *time.Time `json:"createdAt"`
}

type gapOverride struct {
	Start       *time.Time `json:"sourceGapStartTime"`
	End         *time.Time `json:"sourceGapEndTime"`
	Strategy    string     `json:"locationStrategy"`
	Latitude    *float64   `json:"selectedLatitude"`
	Longitude   *float64   `json:"selectedLongitude"`
	BeforeLat   *float64   `json:"sourceBeforeLatitude"`
	BeforeLon   *float64   `json:"sourceBeforeLongitude"`
	Name        *string    `json:"selectedLocationName"`
	FavoriteID  *int64     `json:"selectedFavoriteId"`
	GeocodingID *int64     `json:"selectedGeocodingId"`
	CreatedAt   *time.Time `json:"createdAt"`
}

type nameOverride struct {
	Start     *time.Time `json:"stayStartTime"`
	End       *time.Time `json:"stayEndTime"`
	Name      string     `json:"locationName"`
	CreatedAt *time.Time `json:"createdAt"`
}

// converter collects corrections in the order in which they apply.
type converter struct {
	options *Options
	all     []correction.Imported
	err     error
}

func (c *converter) add(kind generation.EditKind, start, end time.Time, createdAt *time.Time, payload map[string]any) {
	for name, value := range payload {
		if value == nil {
			delete(payload, name)
		}
	}
	text, err := json.Marshal(payload)
	if err != nil {
		c.err = err
		return
	}
	c.all = append(c.all, correction.Imported{Seq: int64(len(c.all) + 1), Kind: kind, AnchorStart: &start, AnchorEnd: &end, AffectedFrom: &start, AffectedTo: &end, Payload: text, CreatedAt: createdAt, UpdatedAt: createdAt})
}

func (c *converter) movement(start, end time.Time, movement string, createdAt *time.Time) {
	c.add(generation.SetMovementType, start, end, createdAt, map[string]any{"movementType": movement})
}

// value makes a nil pointer a nil, so that it is left out.
func value[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

const movements = " WALK BICYCLE RUNNING CAR MOTORCYCLE PUBLIC_TRANSPORT TRAIN FLIGHT BOAT UNKNOWN "

func isMovement(name string) bool { return name != "" && strings.Contains(movements, " "+name+" ") }

func (c *converter) usable(start, end *time.Time) bool {
	return start != nil && end != nil && end.After(*start) && c.options.includes(*start)
}

func convertOverrides(lists map[string]jsontext.Value, o *Options) ([]correction.Imported, error) {
	c := &converter{options: o}
	var splits []splitOverride
	var changes []movementOverride
	var gaps []gapOverride
	var names []nameOverride
	for name, into := range map[string]any{"tripStaySplitOverrides": &splits, "tripMovementOverrides": &changes, "dataGapStayOverrides": &gaps, "stayNameOverrides": &names} {
		if lists[name] != nil {
			if err := lenient.Unmarshal(lists[name], into); err != nil {
				return nil, err
			}
		}
	}
	for _, s := range splits {
		if s.Trip == nil || !c.usable(s.Start, s.End) {
			continue
		}
		payload := map[string]any{"latitude": value(s.Latitude), "longitude": value(s.Longitude), "locationName": value(s.Name), "locationNameCustom": s.Custom, "favoriteId": value(s.FavoriteID),
			"geocodingId": value(s.GeocodingID), "explanation": "MANUAL_SPLIT", "carveExplanation": "MANUAL_SPLIT"}
		if isMovement(s.Movement) {
			payload["movementType"] = s.Movement
		}
		c.add(generation.ForceStay, *s.Start, *s.End, s.CreatedAt, payload)
		if !isMovement(s.Movement) || s.TripSeconds == nil || *s.TripSeconds <= 0 {
			continue
		}
		if s.Start.After(*s.Trip) {
			c.movement(*s.Trip, *s.Start, s.Movement, s.CreatedAt)
		}
		if end := s.Trip.Add(time.Duration(*s.TripSeconds) * time.Second); s.End.Before(end) {
			c.movement(*s.End, end, s.Movement, s.CreatedAt)
		}
	}
	for _, m := range changes {
		if m.Trip == nil || m.Seconds == nil || *m.Seconds <= 0 || !isMovement(m.Movement) || !o.includes(*m.Trip) {
			continue
		}
		c.movement(*m.Trip, m.Trip.Add(time.Duration(*m.Seconds)*time.Second), m.Movement, m.CreatedAt)
	}
	for _, g := range gaps {
		if !c.usable(g.Start, g.End) {
			continue
		}
		if g.Latitude == nil {
			g.Latitude = g.BeforeLat
		}
		if g.Longitude == nil {
			g.Longitude = g.BeforeLon
		}
		payload := map[string]any{"latitude": value(g.Latitude), "longitude": value(g.Longitude), "locationName": value(g.Name), "favoriteId": value(g.FavoriteID), "geocodingId": value(g.GeocodingID),
			"explanation": "MANUAL_GAP_STAY"}
		if g.Name == nil || g.Strategy == "LATEST_POINT" {
			payload["resolveLocationName"] = true
		}
		c.add(generation.ForceStay, *g.Start, *g.End, g.CreatedAt, payload)
	}
	for _, n := range names {
		if c.usable(n.Start, n.End) && strings.TrimSpace(n.Name) != "" {
			c.add(generation.SetVisitName, *n.Start, *n.End, n.CreatedAt, map[string]any{"visitName": n.Name})
		}
	}
	return c.all, c.err
}
