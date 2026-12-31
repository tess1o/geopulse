package favorite

import (
	"context"
	"slices"
	"time"
	"uuid"
)

var epoch = time.Unix(0, 0).UTC() // where a rebuild of the whole timeline starts

// edit is one or more changes in one transaction. Every change is saved at once; finish then checks what they add up to.
type edit struct {
	store    store
	timeline Timeline
	versions map[int64]*Version // those that are locked

	histories   []uuid.UUID // new and changed ones
	created     []uuid.UUID // of these the new ones, which begin with revision 0
	rebuildFrom *time.Time
	favoriteID  *int64 // the first that was created or changed
}

func (e *edit) lockOne(ctx context.Context, id int64, revision *int64) (*Version, error) {
	owners, err := e.store.owners(ctx, []int64{id})
	if err != nil {
		return nil, err
	}
	o, ok := owners[id]
	if !ok {
		return nil, errNotFound()
	}
	if o.UserID != e.store.userID {
		return nil, errAccessDenied()
	}
	if err := e.lock(ctx, []int64{id}, map[uuid.UUID]*int64{o.HistoryID: revision}); err != nil {
		return nil, err
	}
	v, ok := e.versions[id]
	if !ok {
		return nil, errNotFound() // it was deleted a moment ago
	}
	return v, nil
}

// lock keeps others from changing histories, checks their revisions, and only then reads the versions: before, somebody
// else might still have changed them.
func (e *edit) lock(ctx context.Context, ids []int64, expected map[uuid.UUID]*int64) error {
	var histories []uuid.UUID
	for id := range expected {
		histories = append(histories, id)
	}
	actual, err := e.store.lock(ctx, histories)
	if err != nil {
		return err
	}
	for id, revision := range expected {
		current, ok := actual[id]
		if !ok {
			return errHistoryNotFound()
		}
		if revision != nil && *revision != current {
			return errHistoryChanged(id, *revision, current)
		}
	}
	versions, err := e.store.byID(ctx, ids)
	for _, v := range versions {
		e.versions[v.ID] = v
	}
	return err
}

// changed notes what a change concerns. The timeline stays as it is when from is nil.
func (e *edit) changed(history uuid.UUID, from *time.Time) {
	if !slices.Contains(e.histories, history) {
		e.histories = append(e.histories, history)
	}
	e.rebuildFrom = earliest(e.rebuildFrom, from)
}

func (e *edit) favorite(id int64) {
	if e.favoriteID == nil {
		e.favoriteID = &id
	}
}

// finish checks the periods of the changed histories and requests the rebuild.
func (e *edit) finish(ctx context.Context) error {
	versions, err := e.store.ofHistories(ctx, e.histories...)
	if err != nil {
		return err
	}
	last := map[uuid.UUID]*Version{}
	for _, v := range versions {
		if before := last[v.HistoryID]; before != nil &&
			(before.ValidUntil == nil || v.ValidFrom == nil || before.ValidUntil.After(*v.ValidFrom)) {
			return errOverlap(before, v)
		}
		last[v.HistoryID] = v
	}
	changed := slices.DeleteFunc(slices.Clone(e.histories), func(id uuid.UUID) bool { return slices.Contains(e.created, id) })
	if err := e.store.increaseRevisions(ctx, changed); err != nil || e.rebuildFrom == nil {
		return err
	}
	return e.timeline.RequestRebuild(ctx, e.store.db, e.store.userID, *e.rebuildFrom)
}

func (e *edit) add(ctx context.Context, v *Version) error {
	if err := e.store.insert(ctx, v); err != nil {
		return err
	}
	e.favorite(v.ID)
	e.created = append(e.created, v.HistoryID)
	e.changed(v.HistoryID, new(start(v.ValidFrom)))
	return nil
}

func (e *edit) update(ctx context.Context, v *Version, changes Changes) error {
	if err := checkType(v, changes.Location); err != nil {
		return err
	}
	renamed := v.Name != changes.Name
	v.Name, v.City, v.Country = changes.Name, changes.City, changes.Country
	if err := e.store.update(ctx, v); err != nil {
		return err
	}
	var from *time.Time
	if changes.Location != nil {
		moved, err := e.store.move(ctx, v, changes.Location.Geometry)
		if err != nil {
			return err
		}
		if moved {
			from = new(start(v.ValidFrom))
		}
	}
	if renamed {
		if err := e.timeline.FavoriteRenamed(ctx, e.store.db, e.store.userID, v.ID); err != nil {
			return err
		}
	}
	e.favorite(v.ID)
	e.changed(v.HistoryID, from)
	return nil
}

func (e *edit) setPeriod(ctx context.Context, v *Version, from, until *time.Time) error {
	if from != nil && until != nil && !from.Before(*until) {
		return errPeriodOrder()
	}
	var changedFrom *time.Time
	if !same(from, v.ValidFrom) {
		changedFrom = earliest(new(start(from)), new(start(v.ValidFrom)))
	}
	if !same(until, v.ValidUntil) {
		changedFrom = earliest(changedFrom, earliest(until, v.ValidUntil))
	}
	v.ValidFrom, v.ValidUntil = from, until
	if err := e.store.update(ctx, v); err != nil {
		return err
	}
	e.favorite(v.ID)
	e.changed(v.HistoryID, changedFrom)
	return nil
}

func (e *edit) split(ctx context.Context, v *Version, at time.Time, changes Changes) error {
	// Both sides must keep a period.
	if v.ValidFrom != nil && !at.After(*v.ValidFrom) || v.ValidUntil != nil && !at.Before(*v.ValidUntil) {
		return errOutsidePeriod(v)
	}
	if err := checkType(v, changes.Location); err != nil {
		return err
	}
	next := &Version{HistoryID: v.HistoryID, Type: v.Type, Name: changes.Name, City: v.City, Country: v.Country,
		ValidFrom: &at, ValidUntil: v.ValidUntil, Geometry: v.Geometry}
	if changes.City != nil {
		next.City = changes.City
	}
	if changes.Country != nil {
		next.Country = changes.Country
	}
	if changes.Location != nil {
		next.Geometry = changes.Location.Geometry
	}
	v.ValidUntil = &at
	if err := e.store.update(ctx, v); err != nil {
		return err
	}
	return e.addVersion(ctx, next)
}

func (e *edit) resume(ctx context.Context, v *Version, at time.Time) error {
	if v.ValidUntil == nil {
		return errNotEnded(v)
	}
	if at.Before(*v.ValidUntil) {
		return errStillApplies(v)
	}
	versions, err := e.store.ofHistories(ctx, v.HistoryID)
	if err != nil {
		return err
	}
	var until *time.Time
	for _, other := range versions {
		if !at.Before(start(other.ValidFrom)) && (other.ValidUntil == nil || at.Before(*other.ValidUntil)) {
			return errOtherApplies(v, other)
		}
		if other.ValidFrom != nil && other.ValidFrom.After(at) {
			until = earliest(until, other.ValidFrom)
		}
	}
	return e.addVersion(ctx, &Version{HistoryID: v.HistoryID, Type: v.Type, Name: v.Name, City: v.City, Country: v.Country,
		ValidFrom: &at, ValidUntil: until, Geometry: v.Geometry})
}

// addVersion adds a version to an existing history.
func (e *edit) addVersion(ctx context.Context, v *Version) error {
	if err := e.store.insert(ctx, v); err != nil {
		return err
	}
	e.favorite(v.ID)
	e.changed(v.HistoryID, v.ValidFrom)
	return nil
}

func (e *edit) undo(ctx context.Context, v *Version) error {
	versions, err := e.store.ofHistories(ctx, v.HistoryID)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(versions, func(other *Version) bool { return v.ValidFrom != nil && same(other.ValidUntil, v.ValidFrom) })
	if i < 0 {
		return errNothingToUndo(v)
	}
	before := versions[i]
	if locked, ok := e.versions[before.ID]; ok {
		before = locked // later changes in this transaction must see its new end
	}
	if err := e.delete(ctx, v); err != nil {
		return err
	}
	before.ValidUntil = v.ValidUntil
	e.favorite(before.ID)
	return e.store.update(ctx, before)
}

// delete removes a version. A correction may have chosen it for a stay outside of its period, so the timeline changes from
// the first stay or correction on that refers to it.
func (e *edit) delete(ctx context.Context, v *Version) error {
	used, err := e.timeline.ForgetFavorite(ctx, e.store.db, e.store.userID, v.ID)
	if err != nil {
		return err
	}
	if err := e.store.delete(ctx, v.ID); err != nil {
		return err
	}
	e.changed(v.HistoryID, earliest(new(start(v.ValidFrom)), used))
	return nil
}

func checkType(v *Version, l *Location) error {
	switch {
	case l == nil || l.Type == v.Type:
		return nil
	case v.Type == Area:
		return errWrongLocation("An area takes a shape, not a position")
	default:
		return errWrongLocation("A point takes a position, not a shape")
	}
}

// start is when a period begins. Without a start it is the beginning of all timelines.
func start(from *time.Time) time.Time {
	if from == nil {
		return epoch
	}
	return *from
}

// earliest ignores a moment that is nil.
func earliest(a, b *time.Time) *time.Time {
	if a == nil || b != nil && b.Before(*a) {
		return b
	}
	return a
}

func same(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}
