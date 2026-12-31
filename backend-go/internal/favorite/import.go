package favorite

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// Imported is a version of a favorite as archives have it. IDs are those of the other GeoPulse.
type Imported struct {
	ID        int64          `json:"id"`
	Name      string         `json:"name"`
	City      *string        `json:"city"`
	Country   *string        `json:"country"`
	Latitude  *float64       `json:"latitude"` // of a point
	Longitude *float64       `json:"longitude"`
	Geometry  jsontext.Value `json:"geometry"` // of an area; old archives have only the corners
	North     *float64       `json:"northEastLatitude"`
	East      *float64       `json:"northEastLongitude"`
	South     *float64       `json:"southWestLatitude"`
	West      *float64       `json:"southWestLongitude"`
	From      *time.Time     `json:"validFrom"`
	Until     *time.Time     `json:"validUntil"`
	HistoryID *uuid.UUID     `json:"historyId"`
}

func (f *Imported) version(area bool) (*Version, error) {
	v := &Version{Type: Point, Name: f.Name, City: f.City, Country: f.Country, ValidFrom: f.From, ValidUntil: f.Until}
	switch {
	case area && f.Geometry.Kind() == '{':
		v.Type, v.Geometry = Area, f.Geometry
	case area && f.North != nil && f.East != nil && f.South != nil && f.West != nil:
		v.Type = Area
		v.Geometry = jsontext.Value(fmt.Sprintf(`{"type":"Polygon","coordinates":[[[%[1]v,%[2]v],[%[3]v,%[2]v],[%[3]v,%[4]v],[%[1]v,%[4]v],[%[1]v,%[2]v]]]}`, *f.West, *f.South, *f.East, *f.North))
	case !area && f.Latitude != nil && f.Longitude != nil:
		v.Geometry = jsontext.Value(fmt.Sprintf(`{"type":"Point","coordinates":[%v,%v]}`, *f.Longitude, *f.Latitude))
	default:
		return nil, fmt.Errorf("favorite %q has no location", f.Name)
	}
	return v, nil
}

// Import adds favorites that are not there yet, and returns the new IDs by the old ones. Versions of one place stay together, unless they overlap others.
func Import(ctx context.Context, tx pg.DB, userID uuid.UUID, points, areas []Imported) (ids map[int64]int64, err error) {
	db, ids := store{tx, userID}, map[int64]int64{}
	histories, changed := map[uuid.UUID]uuid.UUID{}, []uuid.UUID{}
	for i, f := range slices.Concat(points, areas) {
		area := i >= len(points)
		v, err := f.version(area)
		if err != nil {
			return nil, err
		}
		known, err := db.same(ctx, v)
		if err != nil {
			return nil, err
		}
		if known != nil {
			if known.City == nil && v.City != nil || known.Country == nil && v.Country != nil {
				changed = append(changed, known.HistoryID)
				if err := db.completePlace(ctx, known.ID, v.City, v.Country); err != nil {
					return nil, err
				}
			}
			v.ID, v.HistoryID = known.ID, known.HistoryID
		} else {
			if f.HistoryID != nil {
				if history, ok := histories[*f.HistoryID]; ok {
					free, err := db.isFree(ctx, history, v.ValidFrom, v.ValidUntil)
					if err != nil {
						return nil, err
					}
					if free {
						v.HistoryID, changed = history, append(changed, history)
					}
				}
			}
			if err := db.insert(ctx, v); err != nil {
				return nil, err
			}
		}
		if f.HistoryID != nil {
			if _, ok := histories[*f.HistoryID]; !ok {
				histories[*f.HistoryID] = v.HistoryID
			}
		}
		ids[f.ID] = v.ID
	}
	if len(changed) == 0 {
		return ids, nil
	}
	return ids, db.increaseRevisions(ctx, changed)
}
