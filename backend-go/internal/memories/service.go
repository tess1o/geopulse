// Package memories shows once a week what the user did in the same week of the years before.
package memories

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/geonames"
	"github.com/tess1o/geopulse/backend-go/internal/immich"
	"github.com/tess1o/geopulse/backend-go/internal/journey"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

type Users interface {
	Zone(ctx context.Context, userID uuid.UUID) (*time.Location, error)
}

type Service struct {
	db     *pg.Pool
	users  Users
	zones  *geonames.Zones
	photos *immich.Service
}

func NewService(db *pg.Pool, users Users, zones *geonames.Zones, photos *immich.Service) *Service {
	return &Service{db, users, zones, photos}
}

func errEdition(detail, asked string) error {
	return problem.BadRequest("INVALID_MEMORY_EDITION", detail).With(map[string]any{"edition": asked})
}

// Edition returns the memories of a week, or with "" of this one.
func (s *Service) Edition(ctx context.Context, userID uuid.UUID, asked string) (*editionResponse, error) {
	profile, err := s.users.Zone(ctx, userID)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	current := editionOf(dayOf(now, profile))
	e := current
	if strings.TrimSpace(asked) != "" {
		var d day
		if err := d.UnmarshalText([]byte(asked)); err != nil {
			return nil, errEdition("edition must be a date such as 2026-12-13", asked)
		}
		if d.utc().Weekday() != time.Sunday {
			return nil, errEdition("An edition starts on a Sunday", asked)
		}
		if e = edition(d); e > current {
			return nil, errEdition("That edition has not started yet", asked).(*problem.Error).With(map[string]any{"edition": asked, "current": current.first().String()})
		}
	}
	return s.build(ctx, userID, profile, e, e == current, now)
}

// Ready returns how many memories there are in the week that begins on a Sunday. The week itself, told when nothing stands out, is no reason to write to somebody.
func (s *Service) Ready(ctx context.Context, userID uuid.UUID, profile *time.Location, sunday, now time.Time) (int, error) {
	r, err := s.build(ctx, userID, profile, editionOf(dayOf(sunday, profile)), true, now)
	if err != nil {
		return 0, err
	}
	n := 0
	for i := range r.Cards {
		if r.Cards[i].Subject != memorySubject(subjects[week]) {
			n++
		}
	}
	return n, nil
}

// build reads everything as it was at one moment.
func (s *Service) build(ctx context.Context, userID uuid.UUID, profile *time.Location, e edition, current bool, now time.Time) (r *editionResponse, err error) {
	r = &editionResponse{Date: e.first(), Current: current, Next: e.first() + 7, GeneratedAt: now, Cards: []card{}}
	return r, pg.InView(ctx, s.db, func(tx pg.DB) error {
		st := store{tx, userID}
		first, err := st.historyStart(ctx)
		if err != nil || first == nil {
			return err
		}
		r.History = new(dayOf(*first, profile))
		windows := e.windows(*r.History - 1)
		if len(windows) == 0 {
			return nil
		}
		rules, err := st.rules(ctx)
		if err != nil {
			return err
		}
		all, err := s.find(ctx, st, profile, e, windows, rules, now)
		if err != nil {
			return err
		}
		r.Cards, r.Hidden = choose(all.candidates, rules, profile)
		if slices.ContainsFunc(r.Cards, func(c card) bool { return c.Type != "REDISCOVER" }) {
			return nil
		}
		// Nothing of this week stands out, so the week itself is told. A place to rediscover is not about it.
		whole, hidden := findWeek(e, *r.History, profile, all.stays, all.trips, all.context, rules)
		if whole != nil {
			r.Cards = slices.Insert(r.Cards, 0, newCluster(whole).card(profile))
		} else if hidden {
			r.Hidden = max(1, r.Hidden)
		}
		return nil
	})
}

func (s *Service) find(ctx context.Context, st store, profile *time.Location, e edition, windows []period, rules []Rule, now time.Time) (*finder, error) {
	const around = 90 * 24 * time.Hour // to know what was routine then
	regular, err := st.regular(ctx, profile.String(), e.first().addYears(-1).start(profile))
	if err != nil {
		return nil, err
	}
	turn := rotation(st.userID, e, regular, rules)
	var wide []period
	for _, w := range windows {
		wide = append(wide, period{w.from.Add(-around), w.to.Add(around)})
	}
	for _, v := range turn {
		wide = append(wide, period{v.LastStart.Add(-around), v.LastEnd.Add(around)})
	}
	stays, err := st.stays(ctx, join(wide))
	if err != nil {
		return nil, err
	}
	places := make([]journey.Stay, len(stays))
	for i := range stays {
		places[i] = stays[i].place
	}
	known := journey.NewContext(places, profile, now)
	f := newFinder(windows, stays, known)
	f.inferFromStays()
	in := join(append(slices.Clone(windows), f.periods()...))
	trips, err := st.trips(ctx, in)
	if err != nil {
		return nil, err
	}
	notes, err := st.notes(ctx, in)
	if err != nil {
		return nil, err
	}
	labels, err := st.labels(ctx, in)
	if err != nil {
		return nil, err
	}
	named, err := st.namedTrips(ctx, in)
	if err != nil {
		return nil, err
	}
	firsts, err := st.firstVisits(ctx)
	if err != nil {
		return nil, err
	}
	f.addTrips(trips, notes, labels, named)
	f.addNotes(notes)
	f.addNamed(labels, named)
	f.addFirstVisits(firsts)
	if err := s.date(ctx, f.candidates, e, profile); err != nil {
		return nil, err
	}
	if again := rediscovered(turn, known, e, profile); again != nil {
		f.candidates = append(f.candidates, again)
	}
	f.trips = trips
	return f, nil
}

// join puts periods together that touch each other.
func join(all []period) (joined []period) {
	slices.SortStableFunc(all, func(a, b period) int { return a.from.Compare(b.from) })
	for _, p := range all {
		if n := len(joined); n > 0 && !p.from.After(joined[n-1].to) {
			if p.to.After(joined[n-1].to) {
				joined[n-1].to = p.to
			}
		} else {
			joined = append(joined, p)
		}
	}
	return joined
}

// date finds out on which days something was where the user was then, and whether that is in the week.
func (s *Service) date(ctx context.Context, all []*candidate, e edition, profile *time.Location) error {
	var located []*candidate
	var lats, lons []float64
	for _, c := range all {
		c.zone, c.zoneUnknown = profile, true
		if c.anchor != nil {
			located, lats, lons = append(located, c), append(lats, c.anchor.lat), append(lons, c.anchor.lon)
		}
	}
	zones, err := s.zones.At(ctx, lats, lons)
	if err != nil {
		return err
	}
	for i, c := range located {
		if zones[i] == nil || zones[i].Timezone == "" {
			continue
		}
		if location, err := zone.Load(zones[i].Timezone); err == nil {
			c.zone, c.zoneUnknown = location, false
		}
	}
	for _, c := range all {
		c.first, c.last = dayOf(c.start, c.zone), dayOf(c.lastMoment(), c.zone)
		if c.kind == away || c.kind == cityVisit {
			c.yearsAgo, c.startsInWeek, c.qualifies = e.overlap(c.first, c.last)
		} else {
			c.yearsAgo, c.qualifies = e.yearsSince(c.first)
			c.startsInWeek = c.qualifies
		}
	}
	return nil
}

func (v *visited) key() string {
	if v.Favorite {
		return fmt.Sprint("rediscover-fav:", v.PlaceID)
	}
	return fmt.Sprint("rediscover-geo:", v.PlaceID)
}

func placeKey(historyID *string, favoriteID, geocodingID *int64) string {
	switch {
	case historyID != nil:
		return "favhist:" + *historyID
	case favoriteID != nil:
		return fmt.Sprint("favorite:", *favoriteID)
	case geocodingID != nil:
		return fmt.Sprint("geo:", *geocodingID)
	}
	return ""
}

func (v *visited) placeKey() string {
	if v.Favorite {
		return placeKey(v.HistoryID, &v.PlaceID, nil)
	}
	return placeKey(v.HistoryID, nil, &v.PlaceID)
}

func (r *Rule) hidesPlace(v *visited) bool {
	switch r.Kind {
	case "MEMORY":
		return r.SubjectKey == v.key()
	case "PLACE":
		return r.SubjectKey == v.placeKey()
	case "CITY":
		return v.City != "" && v.Country != "" && r.SubjectKey == cityKey(v.Country, v.City)
	case "COUNTRY":
		return v.Country != "" && r.SubjectKey == countryKey(v.Country)
	}
	return false
}

const everyWeeks = 4 // the same place may come again

// rotation returns the places whose turn it is, those to be tried first at the beginning. It is the same in both backends, or the week would change with them.
func rotation(userID uuid.UUID, e edition, all []visited, rules []Rule) (turn []*visited) {
	hash := func(text string) string {
		sum := sha256.Sum256([]byte(text))
		return hex.EncodeToString(sum[:])
	}
	type ordered struct {
		v     *visited
		order string
	}
	var eligible []ordered
	for i := range all {
		v := &all[i]
		if slices.ContainsFunc(rules, func(r Rule) bool { return r.hidesPlace(v) }) {
			continue
		}
		var code int32 // String.hashCode
		for _, c := range []byte(hash(userID.String() + "|phase|" + v.key())) {
			code = 31*code + int32(c)
		}
		if mod(e.number()-mod(int(code), everyWeeks), everyWeeks) == 0 {
			eligible = append(eligible, ordered{v, hash(userID.String()+"|"+v.key()) + v.key()})
		}
	}
	slices.SortFunc(eligible, func(a, b ordered) int { return strings.Compare(a.order, b.order) })
	for i := range min(5, len(eligible)) {
		turn = append(turn, eligible[(mod(e.number(), len(eligible))+i)%len(eligible)].v)
	}
	return turn
}

func mod(a, b int) int { return ((a % b) + b) % b }

// rediscovered returns the first place that was neither home nor routine, or nil.
func rediscovered(turn []*visited, known *journey.Context, e edition, profile *time.Location) *candidate {
	for _, v := range turn {
		key := fmt.Sprint("geocoding:", v.PlaceID)
		if v.Favorite {
			key = fmt.Sprint("favorite:", v.PlaceID)
		}
		if home := known.HomeAt(v.LastStart); home != nil && home.Key == key || known.IsRoutine(key, v.LastStart) {
			continue
		}
		c := newCandidate(rediscover, v.PlaceID, v.LastStart, v.LastEnd)
		c.headline, c.key, c.zone = v.Name, v.key(), profile
		c.at(v.placeKey(), v.Name, v.City, v.Country)
		c.visitDays, c.seconds = &v.VisitDays, v.Seconds
		c.firstVisit, c.lastVisit = new(dayOf(v.FirstStart, profile)), new(dayOf(v.LastStart, profile))
		c.placeID, c.placeType = v.PlaceID, strings.TrimSuffix(key, fmt.Sprint(":", v.PlaceID))
		c.first, c.last = *c.lastVisit, *c.lastVisit
		c.qualifies, c.startsInWeek = true, true
		then, now := c.last.utc(), e.first().utc()
		if c.yearsAgo = now.Year() - then.Year(); now.Month() < then.Month() || now.Month() == then.Month() && now.Day() < then.Day() {
			c.yearsAgo--
		}
		return c
	}
	return nil
}

func errRule(detail string) error { return problem.BadRequest("INVALID_HIDDEN_MEMORY", detail) }

// Hide returns the rule, and whether it is new.
func (s *Service) Hide(ctx context.Context, userID uuid.UUID, r Rule) (*Rule, bool, error) {
	const mostKey, mostLabel = 2000, 500
	r.SubjectKey, r.Label = strings.TrimSpace(r.SubjectKey), strings.TrimSpace(r.Label)
	length := func(text string) int { return len(utf16.Encode([]rune(text))) }
	dated := r.Kind == "EVENT" || r.Kind == "DATES"
	switch {
	case r.SubjectKey == "" || length(r.SubjectKey) > mostKey:
		return nil, false, errRule("subjectKey must be 1 to 2000 characters")
	case r.Label == "" || length(r.Label) > mostLabel:
		return nil, false, errRule("label must be 1 to 500 characters")
	case !dated && (r.DateFrom != nil || r.DateTo != nil):
		return nil, false, errRule(string(r.Kind) + " rules have no dates")
	case dated && (r.DateFrom == nil || r.DateTo == nil):
		return nil, false, errRule(string(r.Kind) + " rules need dateFrom and dateTo")
	case dated && *r.DateFrom > *r.DateTo:
		return nil, false, errRule("dateFrom must not be after dateTo")
	}
	if dated {
		period := r.DateFrom.String() + "/" + r.DateTo.String()
		target, ok := strings.CutSuffix(r.SubjectKey, "@"+period)
		if r.Kind == "DATES" && r.SubjectKey != "dates:"+period || r.Kind == "EVENT" && (!ok || target == "") {
			return nil, false, errRule("subjectKey must end with the rule's dates, " + period)
		}
	}
	return store{s.db, userID}.addRule(ctx, &r)
}

func (s *Service) Unhide(ctx context.Context, userID uuid.UUID, id int64) error {
	found, err := store{s.db, userID}.deleteRule(ctx, id)
	if err == nil && !found {
		err = problem.NotFound("HIDDEN_MEMORY_NOT_FOUND", "Hidden memory rule not found").With(map[string]any{"id": id})
	}
	return err
}
