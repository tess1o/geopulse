package immich

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

// Photos can fill the days on which nothing was recorded: those that were taken near each other make a stay.
const (
	stayRadius      = 150              // meters from the middle of a stay
	photoPause      = 2 * time.Hour    // longer between two photos: another stay
	shortestStay    = 15 * time.Minute // also of a single photo
	PointInterval   = 5 * time.Minute  // between the points of a stay
	beforeNextStay  = PointInterval + time.Minute
	maxListedStays  = 500
	planningTimeout = 15 * time.Minute
)

//openapi:schema ImmichTimelineImportRequest
type PhotoFilter struct {
	// Only use photos in at least one of these Immich albums. All photos when empty.
	AlbumIDs []string `json:"albumIds"`
	// Only use photos taken at or after this time. Send together with endTime.
	From *time.Time `json:"startTime" example:"2015-01-01T00:00:00Z"`
	// Only use photos taken at or before this time. Send together with startTime.
	To *time.Time `json:"endTime" example:"2015-12-31T23:59:59Z"`
}

func (f *PhotoFilter) check() error {
	var albums []string
	for _, id := range f.AlbumIDs {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(albums, id) {
			albums = append(albums, id)
		}
	}
	f.AlbumIDs = albums
	switch {
	case (f.From == nil) != (f.To == nil):
		return problem.BadRequest("INVALID_DATE_RANGE", "startTime and endTime must be sent together")
	case f.From != nil && f.From.After(*f.To):
		return problem.BadRequest("INVALID_DATE_RANGE", "Start time must be before end time")
	}
	return nil
}

// Stay is where some photos were taken.
type Stay struct {
	Start, End time.Time
	Lat, Lon   float64
	Photos     []string // IDs
}

// Plan are the stays photos make, and the photos that make none.
type Plan struct {
	Found   int
	Stays   []Stay
	Skipped Skipped
	Days    []string // that get stays
}

//openapi:schema Skipped
type Skipped struct {
	// Videos and other assets that are not images.
	NotAnImage int `json:"notAnImage"`
	// Photos of another Immich user, for example shared by a partner.
	NotOwned int `json:"notOwned"`
	// Archived, hidden, locked or trashed photos.
	Hidden int `json:"archivedOrHidden"`
	// Photos without a capture time.
	NoTime int `json:"noTime"`
	// Photos without a usable location.
	NoLocation int `json:"noLocation"`
	// Photos on days that already have tracked GPS data.
	HasTracking int `json:"dayHasTracking"`
}

func errPlan(detail string) error {
	return problem.Internal("IMPORT_FAILED", detail)
}

// Plan asks Immich for the photos and makes stays of them. Nothing is saved.
func (s *Service) Plan(ctx context.Context, userID uuid.UUID, f PhotoFilter) (*Plan, error) {
	if err := f.check(); err != nil {
		return nil, err
	}
	l, err := s.Library(ctx, userID)
	if err != nil {
		return nil, err
	}
	if l == nil {
		return nil, ErrNotConnected
	}
	ctx, stop := context.WithTimeout(ctx, planningTimeout)
	defer stop()
	owner, err := l.Owner(ctx)
	if err != nil {
		return nil, errPlan("GeoPulse could not identify your Immich user. Make sure the Immich API key has the user.read permission. Could not read photos from Immich: " + err.Error())
	}
	q := question{Type: image, WithExif: true}
	if f.From != nil {
		q.TakenAfter, q.TakenBefore = instant(*f.From), instant(*f.To)
	}
	searches := [][]string{nil}
	if len(f.AlbumIDs) > 0 {
		searches = nil
		for _, id := range f.AlbumIDs {
			searches = append(searches, []string{id})
		}
	}
	var assets []asset
	seen := map[string]bool{}
	for _, albums := range searches {
		q.AlbumIDs = albums
		found, complete, err := l.server.all(ctx, ctx, q)
		if err != nil {
			return nil, errPlan("Could not read photos from Immich: " + err.Error())
		}
		if !complete {
			return nil, errPlan("Immich returned more photos than GeoPulse reads at once. Choose a shorter period or some albums.")
		}
		for _, a := range found {
			if !seen[a.ID] {
				seen[a.ID] = true
				assets = append(assets, a)
			}
		}
	}
	config, err := s.configs.ForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	timezone, err := store{s.db}.timezone(ctx, userID)
	if err != nil {
		return nil, err
	}
	local := zone.OrUTC(timezone)
	plan := &Plan{Found: len(assets)}
	stays := group(plan.usable(assets, owner), max(shortestStay, time.Duration(config.StaypointMinDurationMinutes)*time.Minute))
	return plan, s.keepUntracked(ctx, plan, userID, stays, local)
}

// CanPlan checks a filter and that there is a server, before a job begins.
func (s *Service) CanPlan(ctx context.Context, userID uuid.UUID, f *PhotoFilter) error {
	if err := f.check(); err != nil {
		return err
	}
	l, err := s.Library(ctx, userID)
	if err == nil && l == nil {
		err = ErrNotConnected
	}
	return err
}

// ErrNotConnected tells the user what to do first.
var ErrNotConnected = problem.BadRequest("INVALID_IMMICH_CONFIG", "Connect Immich in your profile before importing photos")

type located struct {
	id       string
	at       time.Time
	lat, lon float64
}

// usable counts the photos that cannot be used.
func (p *Plan) usable(assets []asset, owner string) (photos []located) {
	for i := range assets {
		a := &assets[i]
		switch {
		case a.Type != "" && !strings.EqualFold(a.Type, image):
			p.Skipped.NotAnImage++
		case a.OwnerID != "" && a.OwnerID != owner:
			p.Skipped.NotOwned++
		case a.Archived || a.Trashed || a.Visibility != "" && !strings.EqualFold(a.Visibility, "timeline"):
			p.Skipped.Hidden++
		case a.CreatedAt == nil:
			p.Skipped.NoTime++
		case !a.Exif.hasLocation():
			p.Skipped.NoLocation++
		default:
			photos = append(photos, located{a.ID, a.CreatedAt.UTC(), *a.Exif.Latitude, *a.Exif.Longitude})
		}
	}
	return photos
}

// hasLocation does not believe 0, 0, which some programs write when they know nothing.
func (e *exif) hasLocation() bool {
	return e != nil && e.Latitude != nil && e.Longitude != nil && (*e.Latitude != 0 || *e.Longitude != 0) && math.Abs(*e.Latitude) <= 90 && math.Abs(*e.Longitude) <= 180
}

func group(photos []located, shortest time.Duration) []Stay {
	slices.SortFunc(photos, func(a, b located) int { return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.id, b.id)) })
	var stays []Stay
	var north, east float64 // sums of the current stay
	for _, p := range photos {
		n := len(stays) - 1
		if n < 0 || p.at.Sub(stays[n].End) > photoPause || geo.Distance(stays[n].Lat, stays[n].Lon, p.lat, p.lon) > stayRadius {
			stays = append(stays, Stay{Start: p.at})
			north, east, n = 0, 0, n+1
		}
		s := &stays[n]
		s.End, s.Photos = p.at, append(s.Photos, p.id)
		north, east = north+p.lat, east+p.lon
		s.Lat, s.Lon = north/float64(len(s.Photos)), east/float64(len(s.Photos))
	}
	for i := range stays {
		s := &stays[i]
		end := s.Start.Add(shortest)
		if i+1 < len(stays) { // so that the time between them is a gap
			if latest := stays[i+1].Start.Add(-beforeNextStay); latest.Before(end) {
				end = latest
			}
		}
		if end.After(s.End) {
			s.End = end
		}
	}
	return stays
}

// Times are when a stay gets a point: from its start to exactly its end.
func (s *Stay) Times() (times []time.Time) {
	for t := s.Start; t.Before(s.End); t = t.Add(PointInterval) {
		times = append(times, t)
	}
	return append(times, s.End)
}

// days are the days of the user a stay touches.
func (s *Stay) days(zone *time.Location) (days []string) {
	last := s.End.In(zone).Format(time.DateOnly)
	y, m, d := s.Start.In(zone).Date()
	for day := time.Date(y, m, d, 0, 0, 0, 0, time.UTC); ; day = day.AddDate(0, 0, 1) {
		text := day.Format(time.DateOnly)
		if days = append(days, text); text >= last {
			return days
		}
	}
}

// keepUntracked leaves out stays on days on which something was recorded.
func (s *Service) keepUntracked(ctx context.Context, plan *Plan, userID uuid.UUID, stays []Stay, zone *time.Location) error {
	var days []string
	for i := range stays {
		days = append(days, stays[i].days(zone)...)
	}
	slices.Sort(days)
	days = slices.Compact(days)
	starts, ends := make([]time.Time, len(days)), make([]time.Time, len(days))
	for i, text := range days {
		day, err := time.Parse(time.DateOnly, text)
		if err != nil {
			return err
		}
		starts[i], ends[i] = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, zone), time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, zone)
	}
	numbers, err := store{s.db}.tracked(ctx, userID, starts, ends)
	if err != nil {
		return err
	}
	tracked := map[string]bool{}
	for _, n := range numbers {
		tracked[days[n]] = true
	}
	for i := range stays {
		covered := stays[i].days(zone)
		if slices.ContainsFunc(covered, func(day string) bool { return tracked[day] }) {
			plan.Skipped.HasTracking += len(stays[i].Photos)
			continue
		}
		plan.Stays, plan.Days = append(plan.Stays, stays[i]), append(plan.Days, covered...)
	}
	slices.Sort(plan.Days)
	plan.Days = slices.Compact(plan.Days)
	return nil
}
