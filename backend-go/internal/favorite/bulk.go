package favorite

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// Batch is several changes that are made together or not at all: additions, updates, operations and deletions, in this
// order.
type Batch struct {
	Add        []New
	Updates    []BatchUpdate
	Operations []Operation
	Delete     []int64
	// Revisions are those of the histories the client has seen. Operations need them; for the rest they are optional.
	Revisions map[uuid.UUID]int64
}

type BatchUpdate struct {
	ID      int64
	Changes Changes
}

// Operation changes the history of a favorite.
type Operation struct {
	Type        OperationType
	ID          int64
	At          *time.Time // for all but SetPeriod
	From, Until *time.Time // for SetPeriod
	Changes     Changes    // for Split
}

//openapi:schema OperationType
type OperationType string

const (
	SetPeriod  OperationType = "PERIOD"
	Split      OperationType = "SPLIT"
	Resume     OperationType = "RESUME"
	UndoChange OperationType = "UNDO_CHANGE"
)

func (s *Service) Apply(ctx context.Context, userID uuid.UUID, b Batch) (*Result, error) {
	ids, err := b.targets()
	if err != nil {
		return nil, err
	}
	for i := range b.Updates {
		if err := s.checkShape(ctx, b.Updates[i].Changes.Location); err != nil {
			return nil, err
		}
	}
	for i := range b.Operations {
		if err := s.checkShape(ctx, b.Operations[i].Changes.Location); err != nil {
			return nil, atOperation(err, i)
		}
	}
	var added []*Version
	for _, favorite := range b.Add {
		v, err := s.prepare(ctx, userID, favorite)
		if err != nil {
			return nil, err
		}
		added = append(added, v)
	}
	result, err := s.change(ctx, userID, func(e *edit) error { return e.apply(ctx, &b, ids, added) })
	return result, b.blameOperation(err)
}

// targets returns the favorites a batch changes. It refuses changes that contradict each other.
func (b *Batch) targets() ([]int64, error) {
	if len(b.Add)+len(b.Updates)+len(b.Operations)+len(b.Delete) == 0 {
		return nil, invalid("No favorite changes provided")
	}
	once := map[int64]bool{}
	for _, u := range b.Updates {
		if once[u.ID] {
			return nil, invalid("Duplicate favorite change")
		}
		once[u.ID] = true
	}
	for _, id := range b.Delete {
		if once[id] {
			return nil, invalid("Duplicate or conflicting favorite change")
		}
		once[id] = true
	}
	ids := slices.Collect(maps.Keys(once))
	for _, o := range b.Operations {
		if o.Type == UndoChange && once[o.ID] {
			return nil, invalid("An update and removal cannot target the same favorite")
		}
		if !slices.Contains(ids, o.ID) {
			ids = append(ids, o.ID)
		}
	}
	return ids, nil
}

func (e *edit) apply(ctx context.Context, b *Batch, ids []int64, added []*Version) error {
	if err := e.lockBatch(ctx, b, ids); err != nil {
		return err
	}
	for _, v := range added {
		if err := e.add(ctx, v); err != nil {
			return err
		}
	}
	e.created = nil // a batch counts as a change of what it adds, too
	for _, u := range b.Updates {
		if err := e.update(ctx, e.versions[u.ID], u.Changes); err != nil {
			return err
		}
	}
	for i := range b.Operations {
		if err := e.operate(ctx, &b.Operations[i]); err != nil {
			return atOperation(err, i)
		}
	}
	for _, id := range b.Delete {
		if err := e.delete(ctx, e.versions[id]); err != nil {
			return err
		}
	}
	return nil
}

func (e *edit) lockBatch(ctx context.Context, b *Batch, ids []int64) error {
	owners, err := e.store.owners(ctx, ids)
	if err != nil {
		return err
	}
	expected := map[uuid.UUID]*int64{}
	for _, id := range ids {
		o, ok := owners[id]
		if !ok {
			return invalid("Favorite not found") // a mistake in the batch, not a missing resource
		}
		if o.UserID != e.store.userID {
			return errAccessDenied()
		}
		expected[o.HistoryID] = nil
		if revision, ok := b.Revisions[o.HistoryID]; ok {
			expected[o.HistoryID] = &revision
		}
	}
	for _, o := range b.Operations {
		if expected[owners[o.ID].HistoryID] == nil {
			return invalid("History operations require the revision of every affected history")
		}
	}
	if err := e.lock(ctx, ids, expected); err != nil {
		return err
	}
	for _, id := range ids {
		if e.versions[id] == nil {
			return invalid("Favorite not found") // it was deleted a moment ago
		}
	}
	return nil
}

func (e *edit) operate(ctx context.Context, o *Operation) error {
	v, ok := e.versions[o.ID]
	if !ok {
		return problem.NotFound("FAVORITE_NOT_FOUND", "An earlier change removed this favorite")
	}
	if o.At == nil && (o.Type == Split || o.Type == Resume) {
		return invalid("The change needs a date")
	}
	switch o.Type {
	case SetPeriod:
		return e.setPeriod(ctx, v, o.From, o.Until)
	case Split:
		return e.split(ctx, v, *o.At, o.Changes)
	case Resume:
		return e.resume(ctx, v, *o.At)
	case UndoChange:
		delete(e.versions, o.ID)
		return e.undo(ctx, v)
	default:
		return invalid("Unknown operation " + string(o.Type))
	}
}

// atOperation tells the client which operation of a batch has failed.
func atOperation(err error, i int) error {
	e, ok := errors.AsType[*problem.Error](err)
	if !ok {
		return err
	}
	located := *e
	located.Detail = fmt.Sprintf("Change %d: %s", i+1, e.Detail)
	located.Parameters = map[string]any{"operationIndex": i}
	maps.Copy(located.Parameters, e.Parameters)
	return &located
}

// blameOperation finds the operation behind periods that overlap in the end: the last one that changed such a version.
func (b *Batch) blameOperation(err error) error {
	e, ok := errors.AsType[*problem.Error](err)
	if !ok || e.Parameters["favoriteId"] == nil || e.Parameters["operationIndex"] != nil {
		return err
	}
	for i, o := range slices.Backward(b.Operations) {
		if o.ID == e.Parameters["favoriteId"] || o.ID == e.Parameters["otherFavoriteId"] {
			e.Parameters["operationIndex"] = i
			break
		}
	}
	return e
}

// AddAll adds favorites that do not depend on each other. Those with an impossible period are left out; failures tells why,
// by their position.
func (s *Service) AddAll(ctx context.Context, userID uuid.UUID, favorites []New) (result *Result, ids []int64, failures map[int]string, err error) {
	failures = map[int]string{}
	var added []*Version
	for i, favorite := range favorites {
		if err := favorite.checkPeriod(); err != nil {
			failures[i] = err.Detail
			continue
		}
		v, err := s.prepare(ctx, userID, favorite)
		if err != nil {
			return nil, nil, nil, err
		}
		added = append(added, v)
	}
	if len(added) == 0 {
		return nil, nil, nil, problem.BadRequest("FAVORITES_BULK_CREATE_FAILED", "Failed to add any favorites")
	}
	result, err = s.change(ctx, userID, func(e *edit) error {
		for _, v := range added {
			if err := e.add(ctx, v); err != nil {
				return err
			}
			ids = append(ids, v.ID)
		}
		return nil
	})
	return result, ids, failures, err
}

// SetCities changes the city, the country or both of several favorites; nil stays as it is. Favorites that cannot be
// changed are left out; failures tells why, by their ID.
func (s *Service) SetCities(ctx context.Context, userID uuid.UUID, ids []int64, city, country *string) (failures map[int64]string, err error) {
	_, err = s.change(ctx, userID, func(e *edit) error {
		failures = map[int64]string{}
		owners, err := e.store.owners(ctx, ids)
		if err != nil {
			return err
		}
		var own []int64
		histories := map[uuid.UUID]*int64{}
		for _, id := range ids {
			switch o, ok := owners[id]; {
			case !ok:
				failures[id] = "Favorite not found"
			case o.UserID != userID:
				failures[id] = "Not authorized to edit this favorite"
			default:
				own = append(own, id)
				histories[o.HistoryID] = nil
			}
		}
		if len(own) == 0 {
			return problem.BadRequest("FAVORITES_BULK_UPDATE_FAILED", "Failed to update any favorites")
		}
		if err := e.lock(ctx, own, histories); err != nil {
			return err
		}
		for _, v := range e.versions {
			if city != nil {
				v.City = city
			}
			if country != nil {
				v.Country = country
			}
			if err := e.store.update(ctx, v); err != nil {
				return err
			}
			e.changed(v.HistoryID, nil)
		}
		return nil
	})
	return failures, err
}

// Selection is which favorites to look up again: those with the IDs, or with All those that fit to the filters.
type Selection struct {
	IDs  []int64
	All  bool
	Type Type   // or empty
	Text string // in the name, the city or the country; or empty
}

// Reconcile asks a provider again for the city and country of favorites in the background. It returns the job; if one is running
// already, it is that one and started is false.
func (s *Service) Reconcile(ctx context.Context, userID uuid.UUID, provider string, selection Selection) (job uuid.UUID, started bool, err error) {
	if known, err := s.addresses.HasProvider(ctx, provider); err != nil {
		return uuid.Nil(), false, err
	} else if !known {
		return uuid.Nil(), false, invalid("Unknown or disabled geocoding provider")
	}
	ids := selection.IDs
	if selection.All {
		versions, err := s.List(ctx, userID)
		if err != nil {
			return uuid.Nil(), false, err
		}
		ids = nil
		for _, v := range versions {
			if selection.fits(v) {
				ids = append(ids, v.ID)
			}
		}
	}
	job, started = s.reconciles.Start(userID, provider, ids, func(ctx context.Context, id int64) error {
		return s.reconcileOne(ctx, userID, id, provider)
	})
	return job, started, nil
}

func (s Selection) fits(v *Version) bool {
	if s.Type != "" && v.Type != s.Type {
		return false
	}
	text := strings.ToLower(s.Text)
	contains := func(name *string) bool { return name != nil && strings.Contains(strings.ToLower(*name), text) }
	return strings.TrimSpace(text) == "" || contains(&v.Name) || contains(v.City) || contains(v.Country)
}

// reconcileOne asks for the address before it locks the favorite, because the provider may take seconds to answer. When it
// does not answer, the favorite keeps its city and country, and the job counts it as failed.
func (s *Service) reconcileOne(ctx context.Context, userID uuid.UUID, id int64, provider string) error {
	found, err := store{s.db, userID}.byID(ctx, []int64{id})
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return errNotFound()
	}
	city, country, err := s.addresses.CityFrom(ctx, userID, provider, found[0].Latitude, found[0].Longitude)
	if err != nil {
		slog.Warn("favorite not reconciled", "favorite", id, "error", err)
		return err
	}
	_, err = s.changeOne(ctx, userID, id, nil, func(e *edit, v *Version) error {
		v.City, v.Country = optional(city), optional(country)
		e.changed(v.HistoryID, nil)
		return e.store.update(ctx, v)
	})
	return err
}

// NormalizationIDs lists every favorite version whose city or country can be normalized.
func (s *Service) NormalizationIDs(ctx context.Context, userID uuid.UUID) ([]int64, error) {
	versions, err := s.List(ctx, userID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(versions))
	for i, v := range versions {
		ids[i] = v.ID
	}
	return ids, nil
}

func (s *Service) NormalizeVersion(ctx context.Context, userID uuid.UUID, id int64, normalize func(pg.DB, *string, *string) (*string, *string, bool, error)) (changed bool, err error) {
	_, err = s.change(ctx, userID, func(e *edit) error {
		v, err := e.lockOne(ctx, id, nil)
		if err != nil {
			return err
		}
		v.City, v.Country, changed, err = normalize(e.store.db, v.City, v.Country)
		if err != nil || !changed {
			return err
		}
		if err := e.store.update(ctx, v); err != nil {
			return err
		}
		e.changed(v.HistoryID, nil)
		return nil
	})
	return changed && err == nil, err
}
