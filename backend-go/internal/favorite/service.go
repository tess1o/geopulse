// Package favorite manages the places users have named: points and areas.
//
// A place can change over time, for example when a café becomes a hairdresser. It then has several versions, each with
// the period it applies to. Together they are its history. A version gives its name to the stays that begin in its
// period, so a change that moves a location or a period also rebuilds the timeline from the first moment it concerns.
package favorite

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/background"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/reconcile"
)

// Timeline is what a change of a favorite does to the timeline, in the same transaction.
type Timeline interface {
	FavoriteRenamed(ctx context.Context, tx pg.DB, userID uuid.UUID, favoriteID int64) error
	// ForgetFavorite removes the stays at a favorite, and returns when the timeline first refers to it, or nil.
	ForgetFavorite(ctx context.Context, tx pg.DB, userID uuid.UUID, favoriteID int64) (usedSince *time.Time, err error)
	RequestRebuild(ctx context.Context, tx pg.DB, userID uuid.UUID, from time.Time) error
	// FavoriteAt returns the favorite a stay at a coordinate would get now, or 0.
	FavoriteAt(ctx context.Context, userID uuid.UUID, lat, lon float64) (id int64, err error)
}

// Rebuilds does requested rebuilds in the background.
type Rebuilds interface {
	// Rebuild returns the job to follow, and whether it is one that was running already and the rebuild comes after it.
	Rebuild(userID uuid.UUID, from time.Time) (job uuid.UUID, queued bool)
}

// Addresses finds the city and the country of a coordinate.
type Addresses interface {
	City(ctx context.Context, userID uuid.UUID, lat, lon float64) (city, country string, err error)
	CityFrom(ctx context.Context, userID uuid.UUID, provider string, lat, lon float64) (city, country string, err error)
	HasProvider(ctx context.Context, name string) (bool, error)
}

type Service struct {
	db         *pg.Pool
	timeline   Timeline
	rebuilds   Rebuilds
	addresses  Addresses
	reconciles *reconcile.Jobs
}

func NewService(db *pg.Pool, timeline Timeline, rebuilds Rebuilds, addresses Addresses, background *background.Group) *Service {
	return &Service{db, timeline, rebuilds, addresses, reconcile.NewJobs(background)}
}

// List returns every version of the user's favorites, the oldest first.
func (s *Service) List(ctx context.Context, userID uuid.UUID) ([]*Version, error) {
	return store{s.db, userID}.all(ctx)
}

// History is a place over time.
type History struct {
	ID       uuid.UUID
	Revision int64
	Versions []*Version // the oldest first; none when the last one was deleted
}

func (s *Service) History(ctx context.Context, userID, id uuid.UUID) (History, error) {
	histories, err := s.histories(ctx, userID, []uuid.UUID{id})
	if err != nil {
		return History{}, err
	}
	if len(histories[0].Versions) == 0 {
		return History{}, errHistoryNotFound()
	}
	return histories[0], nil
}

func (s *Service) histories(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) ([]History, error) {
	versions, err := store{s.db, userID}.ofHistories(ctx, ids...)
	histories := make([]History, len(ids))
	for i, id := range ids {
		histories[i].ID = id
		for _, v := range versions {
			if v.HistoryID == id {
				histories[i].Revision = v.Revision
				histories[i].Versions = append(histories[i].Versions, v)
			}
		}
	}
	return histories, err
}

// Cities returns the cities and countries of the user's favorites.
func (s *Service) Cities(ctx context.Context, userID uuid.UUID) (cities, countries []string, err error) {
	versions, err := s.List(ctx, userID)
	distinct := func(value func(*Version) *string) []string {
		found := map[string]bool{}
		for _, v := range versions {
			if name := value(v); name != nil && strings.TrimSpace(*name) != "" {
				found[*name] = true
			}
		}
		return slices.AppendSeq([]string{}, maps.Keys(found))
	}
	cities = distinct(func(v *Version) *string { return v.City })
	countries = distinct(func(v *Version) *string { return v.Country })
	slices.Sort(cities)
	slices.Sort(countries)
	return cities, countries, err
}

// Result is what a change has led to.
type Result struct {
	FavoriteID  *int64     // the favorite that was created or changed, if it is one
	RebuildFrom *time.Time // nil when the timeline stays as it is
	JobID       *uuid.UUID // of the rebuild
	Queued      bool       // the rebuild waits for the end of another one
	Histories   []History  // those that were changed, as they are now
}

// change makes changes in one transaction, and rebuilds the timeline if they concern it.
func (s *Service) change(ctx context.Context, userID uuid.UUID, work func(*edit) error) (*Result, error) {
	var e *edit
	err := pg.InTx(ctx, s.db, func(tx pg.DB) error {
		e = &edit{store: store{tx, userID}, timeline: s.timeline, versions: map[int64]*Version{}}
		if err := work(e); err != nil {
			return err
		}
		return e.finish(ctx)
	})
	if err != nil {
		return nil, err
	}
	result := &Result{FavoriteID: e.favoriteID, RebuildFrom: e.rebuildFrom}
	if e.rebuildFrom != nil {
		job, queued := s.rebuilds.Rebuild(userID, *e.rebuildFrom)
		result.JobID, result.Queued = &job, queued
	}
	result.Histories, err = s.histories(ctx, userID, e.histories)
	return result, err
}

// changeOne changes one version, if its history has the revision the client has seen. A nil revision is not compared.
func (s *Service) changeOne(ctx context.Context, userID uuid.UUID, id int64, revision *int64, work func(*edit, *Version) error) (*Result, error) {
	return s.change(ctx, userID, func(e *edit) error {
		v, err := e.lockOne(ctx, id, revision)
		if err != nil {
			return err
		}
		return work(e, v)
	})
}

// Changes are new values for a version. Nil means that there is none, but a nil Location stays as it is.
type Changes struct {
	Name          string
	City, Country *string
	Location      *Location
}

func (s *Service) Update(ctx context.Context, userID uuid.UUID, id int64, changes Changes, revision *int64) (*Result, error) {
	if err := s.checkShape(ctx, changes.Location); err != nil {
		return nil, err
	}
	return s.changeOne(ctx, userID, id, revision, func(e *edit, v *Version) error { return e.update(ctx, v, changes) })
}

// SetPeriod changes when a version applies. The versions around it keep their periods.
func (s *Service) SetPeriod(ctx context.Context, userID uuid.UUID, id int64, from, until *time.Time, revision int64) (*Result, error) {
	return s.changeOne(ctx, userID, id, &revision, func(e *edit, v *Version) error { return e.setPeriod(ctx, v, from, until) })
}

// Split lets a version end at a moment, and a new one with the changes apply from then on.
func (s *Service) Split(ctx context.Context, userID uuid.UUID, id int64, at time.Time, changes Changes, revision int64) (*Result, error) {
	if err := s.checkShape(ctx, changes.Location); err != nil {
		return nil, err
	}
	return s.changeOne(ctx, userID, id, &revision, func(e *edit, v *Version) error { return e.split(ctx, v, at, changes) })
}

// Resume lets a version that has ended apply again, until the next version.
func (s *Service) Resume(ctx context.Context, userID uuid.UUID, id int64, at time.Time, revision int64) (*Result, error) {
	return s.changeOne(ctx, userID, id, &revision, func(e *edit, v *Version) error { return e.resume(ctx, v, at) })
}

// UndoChange removes a version. The one before it applies in its period instead.
func (s *Service) UndoChange(ctx context.Context, userID uuid.UUID, id, revision int64) (*Result, error) {
	return s.changeOne(ctx, userID, id, &revision, func(e *edit, v *Version) error { return e.undo(ctx, v) })
}

// Delete removes a version. No favorite applies in its period then.
func (s *Service) Delete(ctx context.Context, userID uuid.UUID, id int64, revision *int64) (*Result, error) {
	return s.changeOne(ctx, userID, id, revision, func(e *edit, v *Version) error { return e.delete(ctx, v) })
}

// Rename changes the name of a version and nothing else.
func (s *Service) Rename(ctx context.Context, userID uuid.UUID, id int64, name string, revision *int64) error {
	_, err := s.changeOne(ctx, userID, id, revision, func(e *edit, v *Version) error {
		return e.update(ctx, v, Changes{Name: name, City: v.City, Country: v.Country})
	})
	return err
}

// New is a favorite to add.
type New struct {
	Name                  string
	Location              Location
	ValidFrom, ValidUntil *time.Time
}

func (n *New) checkPeriod() *problem.Error {
	if n.ValidFrom != nil && n.ValidUntil != nil && !n.ValidFrom.Before(*n.ValidUntil) {
		return invalid("A favorite must start to apply before it stops")
	}
	return nil
}

func (s *Service) Add(ctx context.Context, userID uuid.UUID, favorite New) (*Result, error) {
	v, err := s.prepare(ctx, userID, favorite)
	if err != nil {
		return nil, err
	}
	return s.change(ctx, userID, func(e *edit) error { return e.add(ctx, v) })
}

// NamePlace gives the favorite at a coordinate a name, or adds one. OwnTracks does that when somebody marks a place.
func (s *Service) NamePlace(ctx context.Context, userID uuid.UUID, name string, lat, lon float64) error {
	id, err := s.timeline.FavoriteAt(ctx, userID, lat, lon)
	if err != nil {
		return err
	}
	if id == 0 {
		n := New{Name: name, Location: *position(lat, lon)}
		_, err = s.Add(ctx, userID, n)
		return err
	}
	_, err = s.changeOne(ctx, userID, id, nil, func(e *edit, v *Version) error {
		if v.Name == name {
			return nil
		}
		return e.update(ctx, v, Changes{Name: name, City: v.City, Country: v.Country})
	})
	return err
}

// prepare completes a new favorite with its city and country. That happens before the transaction, because the provider
// may take seconds to answer. The favorite is saved without them when it does not.
func (s *Service) prepare(ctx context.Context, userID uuid.UUID, favorite New) (*Version, error) {
	if err := favorite.checkPeriod(); err != nil {
		return nil, err
	}
	if err := s.checkShape(ctx, &favorite.Location); err != nil {
		if e, ok := errors.AsType[*problem.Error](err); ok {
			var check problem.Check // clients expect this together with what is wrong with the other fields
			check.Invalid("", invalidShape, e.Detail)
			err = check.Err()
		}
		return nil, err
	}
	v := &Version{Type: favorite.Location.Type, Name: favorite.Name, ValidFrom: favorite.ValidFrom, ValidUntil: favorite.ValidUntil,
		Geometry: favorite.Location.Geometry}
	v.City, v.Country = s.city(ctx, userID, favorite.Location.Latitude, favorite.Location.Longitude)
	return v, nil
}

func (s *Service) city(ctx context.Context, userID uuid.UUID, lat, lon float64) (city, country *string) {
	c, k, err := s.addresses.City(ctx, userID, lat, lon)
	if err != nil {
		slog.Warn("no city for a favorite", "error", err)
	}
	return optional(c), optional(k)
}

func optional(name string) *string {
	if name == "" {
		return nil
	}
	return &name
}

// Location is a point or the shape of an area.
type Location struct {
	Type                Type
	Geometry            jsontext.Value // GeoJSON
	Latitude, Longitude float64        // set for an area when its shape is checked
}

// checkShape makes sure that the edges of an area do not cross, and finds a point inside.
func (s *Service) checkShape(ctx context.Context, l *Location) error {
	if l == nil || l.Type == Point {
		return nil
	}
	lat, lon, ok, err := store{db: s.db}.inside(ctx, l.Geometry)
	if err == nil && !ok {
		return invalid("Area must have positive area and no crossing edges")
	}
	l.Latitude, l.Longitude = lat, lon
	return err
}
