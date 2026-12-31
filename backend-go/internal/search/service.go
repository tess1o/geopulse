// Package search finds the days on which something happened: where the user was, how they moved, what they noted, the weather, and photos.
package search

import (
	"context"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/immich"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

type Service struct {
	db       *pg.Pool
	settings *settings.Store
	immich   *immich.Service
	photos   *photos
}

func NewService(db *pg.Pool, settings *settings.Store, immich *immich.Service) *Service {
	return &Service{db, settings, immich, newPhotos()}
}

func (s *Service) weather(ctx context.Context) (bool, error) {
	values, err := s.settings.Get(ctx)
	if err != nil {
		return false, err
	}
	return values.Bool("weather.enabled"), nil
}

// connection is nil when the user has no photo server.
func (s *Service) connection(ctx context.Context, userID uuid.UUID) (*connection, error) {
	l, err := s.immich.Library(ctx, userID)
	if err != nil || l == nil {
		return nil, err
	}
	return &connection{l, connectionKey{userID, l.Revision}}, nil
}

// Capabilities tells which filters this user can have.
func (s *Service) Capabilities(ctx context.Context, userID uuid.UUID) (c Capabilities, err error) {
	if c.Weather, err = s.weather(ctx); err != nil {
		return c, err
	}
	photos, err := s.connection(ctx, userID)
	if err != nil || photos == nil {
		return c, err
	}
	c.Photos, c.PhotoTextSearch = true, s.photos.hasSmart(ctx, photos)
	return c, nil
}

func (s *Service) find(ctx context.Context, userID uuid.UUID, r *request) (*Result, error) {
	return s.findAt(ctx, userID, r, time.Now())
}

// findAt has no transaction: a page may wait for Immich, and should not keep a database connection meanwhile.
func (s *Service) findAt(ctx context.Context, userID uuid.UUID, r *request, now time.Time) (*Result, error) {
	if r.Query == nil {
		return nil, invalid("query", "query is required")
	}
	limit := defaultLimit
	if r.Limit != nil {
		limit = *r.Limit
	}
	if limit < 1 || limit > maxLimit {
		return nil, invalid("limit", fmt.Sprintf("limit must be between 1 and %d", maxLimit))
	}
	q := r.Query
	if err := q.normalize(); err != nil {
		return nil, err
	}
	from, err := parseDate(q.FromDate, "fromDate")
	if err != nil {
		return nil, err
	}
	to, err := parseDate(q.ToDate, "toDate")
	if err != nil {
		return nil, err
	}
	if from != nil && to != nil && to.before(*from) {
		return nil, invalid("fromDate", "fromDate must be on or before toDate")
	}

	store := store{s.db, userID}
	timezone, err := store.timezone(ctx)
	if err != nil {
		return nil, err
	}
	local := zone.OrUTC(timezone)
	page := cursor{Timezone: local.String(), UserID: userID}
	if page.QueryHash, err = hash(q); err != nil {
		return nil, err
	}
	goesOn := r.Cursor != nil
	if goesOn {
		given, err := parseCursor(*r.Cursor, page)
		if err != nil {
			return nil, err
		}
		if from != nil && *from != given.From || to != nil && *to != given.To {
			return nil, invalid("cursor", "cursor does not match this date range")
		}
		page = *given
	}
	if err := store.checkOwner(ctx, q); err != nil {
		return nil, err
	}

	weather, err := s.weather(ctx)
	if err != nil {
		return nil, err
	}
	photos, err := s.connection(ctx, userID)
	if err != nil {
		return nil, err
	}
	result := &Result{Query: q, Timezone: page.Timezone, Days: []Day{}, Sources: Sources{weatherOK, photosOK}, Complete: true}
	if photos == nil {
		result.Sources.Photos = notConfigured
	}
	if q.Weather != nil && !weather {
		result.Sources.Weather = weatherDisabled
		return result, nil
	}
	if q.Photos != nil && photos == nil {
		return result, nil
	}
	if !goesOn {
		first, last, err := store.period(ctx, from, to, local, now)
		if err != nil || first == nil {
			return result, err
		}
		page.From, page.To, page.Before = *first, last, last.plus(1)
	}
	if !page.From.before(page.Before) || q.Text != nil && hasZero(*q.Text) {
		return result, nil
	}
	return result, s.fill(ctx, store, result, page, local, limit, weather, photos)
}

// period is what is searched when the query does not say it: from the first entry of the timeline to today.
func (s store) period(ctx context.Context, from, to *date, local *time.Location, now time.Time) (first *date, last date, err error) {
	if last = dateOf(now.In(local)); to != nil {
		last = *to
	}
	if from == nil {
		begin, err := s.begin(ctx)
		if err != nil || begin == nil {
			return nil, last, err
		}
		from = new(dayOf(*begin, local))
	}
	return from, last, nil
}

// fill finds the days of a page.
func (s *Service) fill(ctx context.Context, store store, r *Result, page cursor, local *time.Location, limit int, weather bool, server *connection) error {
	q := r.Query
	var photos photoDays
	var onlyOn []date
	atMost := limit
	switch {
	case q.smart():
		if photos, r.Sources.Photos = s.photos.smartDays(ctx, server, *q.Photos.Text, page.From, page.To, local); r.Sources.Photos != photosOK {
			return nil
		}
		r.Approximate, onlyOn = true, []date{}
		for d := range photos {
			onlyOn = append(onlyOn, d)
		}
	case q.Photos != nil:
		atMost = maxCandidates
	}
	days, err := store.days(ctx, q, local, page.From, page.Before, atMost+1, onlyOn)
	if err != nil {
		return err
	}

	var next, retry *date
	if q.Photos != nil && !q.smart() {
		found := s.photos.filter(ctx, server, local, days, limit, *q.Photos.HasPhotos)
		days, photos, next, retry = found.days, found.photos, found.next, found.retry
		r.Sources.Photos, r.Complete, r.LimitDay = found.status, !found.incomplete, found.limitDay
	} else {
		if len(days) > limit {
			days, next = days[:limit], &days[limit-1]
		}
		if server != nil && !q.smart() && len(days) > 0 {
			photos, r.Sources.Photos = s.photos.evidence(ctx, server, local, days)
		}
	}
	if r.NextCursor, err = page.at(next); err != nil {
		return err
	}
	if r.RetryCursor, err = page.at(retry); err != nil || len(days) == 0 {
		return err
	}
	if r.Days, err = store.evidence(ctx, q, local, days, weather); err != nil {
		return err
	}
	for i := range r.Days {
		if found := photos[r.Days[i].Date]; found != nil {
			r.Days[i].addPhotos(found, q.Photos != nil)
		}
	}
	return nil
}

// Matches tells whether a search for only this text would find a day. It is asked while the user is typing.
func (s *Service) Matches(ctx context.Context, userID uuid.UUID, text string) (bool, error) {
	q := &Query{Text: &text}
	if err := q.normalize(); err != nil {
		return false, err
	}
	store := store{s.db, userID}
	timezone, err := store.timezone(ctx)
	if err != nil {
		return false, err
	}
	local := zone.OrUTC(timezone)
	first, last, err := store.period(ctx, nil, nil, local, time.Now())
	if err != nil || first == nil || last.before(*first) || strings.ContainsRune(text, 0) {
		return false, err
	}
	days, err := store.days(ctx, q, local, *first, last.plus(1), 1, nil)
	return len(days) > 0, err
}

// checkOwner refuses labels and places of others, and those that do not exist.
func (s store) checkOwner(ctx context.Context, q *Query) error {
	ids := func(t placeType) (all []int64) {
		for _, p := range q.Places {
			if p.Type == t {
				all = append(all, p.ID)
			}
		}
		return all
	}
	for _, check := range []struct {
		ids           []int64
		has           func(context.Context, []int64) (bool, error)
		field, detail string
	}{
		{q.LabelIDs, s.hasLabels, "labelIds", "labelIds contains an unknown label"},
		{ids(favorite), s.hasFavorites, "places.id", "places contains an unknown place"},
		{ids(geocoding), s.seesAddresses, "places.id", "places contains an unknown place"},
	} {
		if len(check.ids) == 0 {
			continue
		}
		if ok, err := check.has(ctx, check.ids); err != nil {
			return err
		} else if !ok {
			return invalid(check.field, check.detail)
		}
	}
	return nil
}
