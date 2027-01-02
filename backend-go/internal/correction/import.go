package correction

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/lenient"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// Imported is a correction as archives have it. IDs are those of the other GeoPulse.
type Imported struct {
	ID           *int64                   `json:"id"`
	GroupID      *uuid.UUID               `json:"groupId"`
	Seq          int64                    `json:"seq"`
	Kind         generation.EditKind      `json:"kind"`
	Version      *int                     `json:"payloadVersion"`
	AnchorStart  *time.Time               `json:"anchorStart"`
	AnchorEnd    *time.Time               `json:"anchorEnd"`
	AffectedFrom *time.Time               `json:"affectedFrom"`
	AffectedTo   *time.Time               `json:"affectedTo"`
	Payload      jsontext.Value           `json:"payload"`
	BeforeValues *generation.BeforeValues `json:"beforeValues"`
	FavoriteID   *int64                   `json:"favoriteId"`
	GeocodingID  *int64                   `json:"geocodingId"`
	Latitude     *float64                 `json:"latitude"`
	Longitude    *float64                 `json:"longitude"`
	PlaceName    *string                  `json:"placeName"`
	Status       string                   `json:"status"`
	SupersededBy *int64                   `json:"supersededById"`
	CreatedAt    *time.Time               `json:"createdAt"`
	UpdatedAt    *time.Time               `json:"updatedAt"`
}

// References has the new IDs of what corrections refer to, by the old ones.
type References struct{ Favorites, Addresses, Trips map[int64]int64 }

func mapped(ids map[int64]int64, id *int64) *int64 {
	if id == nil {
		return nil
	}
	if now, ok := ids[*id]; ok {
		return &now
	}
	return nil // the place is not in the archive
}

var kinds = []generation.EditKind{generation.SetMovementType, generation.SetPlace, generation.SetVisitName, generation.SetRoute, generation.ForceStay, generation.ForceTrip, generation.SetTimes,
	generation.SplitStay, generation.Merge, generation.RemoveEvent}

// Import saves corrections of another account. This one must have none, because the order of all corrections counts. It returns from when the timeline may change.
func Import(ctx context.Context, session *generation.Session, corrections []Imported, ids References) (from *time.Time, err error) {
	if len(corrections) == 0 {
		return nil, nil
	}
	e, err := newEditor(ctx, session)
	if err != nil {
		return nil, err
	}
	if len(e.history) > 0 {
		return nil, errors.New("Timeline edits can only be imported into an account with no timeline edits")
	}
	saved, replaces := map[int64]*generation.Edit{}, map[uuid.UUID]int64{}
	for i := range corrections {
		c := &corrections[i]
		if c.AnchorStart == nil || c.AnchorEnd == nil || c.AffectedFrom == nil || c.AffectedTo == nil || !slices.Contains(kinds, c.Kind) {
			continue
		}
		if c.Version != nil && *c.Version != 1 {
			return nil, fmt.Errorf("Unsupported correction payload version: %d", *c.Version)
		}
		edit, replaced, err := c.edit(ids)
		if err != nil {
			return nil, err
		}
		if err := e.resolve(ctx, edit); err != nil {
			return nil, fmt.Errorf("correction %d of the archive: %w", c.Seq, err)
		}
		if replaced != nil {
			replaces[edit.GroupID] = *replaced
		}
		if err := e.store.insert(ctx, e.UserID, edit); err != nil {
			return nil, err
		}
		if err := e.store.restore(ctx, edit, c); err != nil {
			return nil, err
		}
		if c.ID != nil {
			saved[*c.ID] = edit
		}
		if e.history = append(e.history, edit); from == nil || c.AffectedFrom.Before(*from) {
			from = c.AffectedFrom
		}
	}
	for i := range corrections {
		c := &corrections[i]
		if c.ID == nil || c.SupersededBy == nil || saved[*c.ID] == nil || saved[*c.SupersededBy] == nil {
			continue
		}
		edit := saved[*c.ID]
		edit.SupersededBy = &saved[*c.SupersededBy].ID
		if err := e.store.saveStatus(ctx, edit); err != nil {
			return nil, err
		}
	}
	return from, e.applyReplacements(ctx, replaces)
}

func (c *Imported) edit(ids References) (edit *generation.Edit, replaces *int64, err error) {
	edit = &generation.Edit{Seq: c.Seq, Kind: c.Kind, AnchorStart: microsOf(*c.AnchorStart), AnchorEnd: microsOf(*c.AnchorEnd), AffectedFrom: microsOf(*c.AffectedFrom), AffectedTo: microsOf(*c.AffectedTo),
		BeforeValues: c.BeforeValues, Status: string(c.Status), GroupID: uuid.New()}
	if c.GroupID != nil {
		edit.GroupID = *c.GroupID
	}
	if edit.Status == "" {
		edit.Status = active
	}
	var old struct {
		ReplacesStay *int64 `json:"replacesStaySequence"`
	}
	if len(c.Payload) > 0 {
		if err := errors.Join(json.Unmarshal(c.Payload, &edit.Payload, lenient.Values), json.Unmarshal(c.Payload, &old, lenient.Values)); err != nil {
			return nil, nil, err
		}
	}
	p := &edit.Payload
	favorites, addresses := []**int64{&p.FavoriteID, &p.StartFavoriteID, &p.EndFavoriteID, &p.RightFavoriteID}, []**int64{&p.GeocodingID, &p.StartGeocodingID, &p.EndGeocodingID, &p.RightGeocodingID}
	for _, id := range favorites {
		*id = mapped(ids.Favorites, *id)
	}
	for _, id := range addresses {
		*id = mapped(ids.Addresses, *id)
	}
	p.TripID = mapped(ids.Trips, p.TripID)
	if c.Kind == generation.ForceStay || c.Kind == generation.SetPlace {
		p.FavoriteID, p.GeocodingID = first(p.FavoriteID, mapped(ids.Favorites, c.FavoriteID)), first(p.GeocodingID, mapped(ids.Addresses, c.GeocodingID))
		p.Latitude, p.Longitude, p.LocationName = first(p.Latitude, c.Latitude), first(p.Longitude, c.Longitude), first(p.LocationName, c.PlaceName)
	}
	return edit, old.ReplacesStay, nil
}

func microsOf(t time.Time) Micros { return Micros(t.UnixMicro()) }

// applyReplacements brings archives of old versions into the form of today: a correction that had replaced a stay of another one builds on it now.
func (e *editor) applyReplacements(ctx context.Context, replaces map[uuid.UUID]int64) error {
	for group, seq := range replaces {
		i := slices.IndexFunc(e.history, func(edit *generation.Edit) bool { return edit.Seq == seq })
		if i < 0 {
			continue
		}
		original, members := e.history[i], e.group(group)
		if original.Status == superseded && original.SupersededBy != nil && slices.ContainsFunc(members, func(m *generation.Edit) bool { return m.ID == *original.SupersededBy }) {
			original.Status, original.SupersededBy = active, nil
			if err := e.store.saveStatus(ctx, original); err != nil {
				return err
			}
		}
		if original.Status != active {
			continue
		}
		for _, m := range members {
			if m.Seq == seq || m.Prerequisites() != nil {
				continue
			}
			if m.BeforeValues == nil {
				m.BeforeValues = &generation.BeforeValues{}
			}
			m.BeforeValues.PrerequisiteSequences = []int64{seq}
			if err := e.store.saveBefore(ctx, m); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s store) restore(ctx context.Context, edit *generation.Edit, c *Imported) error {
	return s.restoreState(ctx, pg.Args{"id": edit.ID, "status": edit.Status, "created": c.CreatedAt, "updated": c.UpdatedAt})
}
