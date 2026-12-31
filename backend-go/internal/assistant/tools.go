package assistant

import (
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// The descriptions of the tools for models. Those for the chat have hints that MCP clients get as instructions.
var (
	//go:embed chat-tools.json
	chatTools []byte
	//go:embed mcp-tools.json
	mcpTools []byte
)

// tools are all that a model can use. What they return is sent as JSON.
var tools map[string]func(*question) (any, error)

func init() { // not in the declaration, because the tools use what uses them
	tools = map[string]func(*question) (any, error){
		"getTodayDate": func(q *question) (any, error) {
			today := time.Now().In(q.zone())
			return fmt.Sprintf("Today's date is: %s (current year is %d)", today.Format(time.DateOnly), today.Year()), nil
		},

		"queryTimeline": func(q *question) (any, error) { return q.timeline() },
		"getVisitedLocations": func(q *question) (any, error) {
			t, err := q.timeline()
			return part(t, err, func() any { return t.Stays })
		},
		"getTripMovements": func(q *question) (any, error) {
			t, err := q.timeline()
			return part(t, err, func() any { return t.Trips })
		},
		"getRoutePatterns": func(q *question) (any, error) {
			t, err := q.timeline()
			return part(t, err, func() any { return t.routes() })
		},
		"getStayStats":   stayStatistics,
		"getTripStats":   tripStatistics,
		"searchTimeline": searchTimeline,
		"explainTimelineEvent": func(q *question) (any, error) {
			kind, id := q.needOneOf("kind", "STAY", "TRIP", "DATA_GAP"), q.id("id")
			path := map[string]string{"STAY": "stays", "TRIP": "trips", "DATA_GAP": "data-gaps"}[kind]
			v, err := q.get("/timeline/"+path+"/"+id+"/explanation", nil)
			return v, ifMissing(err, fail("TIMELINE_EVENT_NOT_FOUND", "Timeline event not found. Use the id of a stay or trip returned by queryTimeline.").with("kind", kind).with("id", jsontext.Value(id)))
		},

		"listAccessibleTimelineFriends": func(q *question) (any, error) { return q.friendsWith(timelineAccess) },
		"listAccessibleLiveFriends":     func(q *question) (any, error) { return q.friendsWith(liveAccess) },
		"getFriendLiveLocation":         friendLocation,

		"getCurrentStatus":   func(q *question) (any, error) { return q.get("/users/me/status", nil) },
		"listFavoritePlaces": func(q *question) (any, error) { return q.get("/favorites", nil) },
		"searchVisitedPlaces": func(q *question) (any, error) {
			text, kind := q.needText("query"), q.oneOf("type", "PLACE", "CITY", "COUNTRY")
			if utf8.RuneCountInString(text) < 2 {
				q.wrong("query", "query must be at least 2 characters")
			}
			return q.get("/location-analytics/search", url.Values{"q": {text}, "type": {strings.ToLower(kind)}})
		},
		"getPlaceDetails": func(q *question) (any, error) {
			path, missing := q.place()
			v, err := q.get(path, nil)
			return v, ifMissing(err, missing)
		},
		"getPlaceVisits": placeVisits,
		"listVisitedCities": func(q *question) (any, error) {
			return q.longestFirst("/location-analytics/cities")
		},
		"listVisitedCountries": func(q *question) (any, error) {
			return q.longestFirst("/location-analytics/countries")
		},
		"getCityDetails": func(q *question) (any, error) {
			name := q.needText("name")
			v, err := q.get("/location-analytics/cities/"+url.PathEscape(name), nil)
			return v, ifMissing(err, fail("CITY_NOT_FOUND", "No visits recorded in this city. Use searchVisitedPlaces or listVisitedCities for exact names.").with("name", name))
		},
		"getCountryDetails": func(q *question) (any, error) {
			name := q.needText("name")
			v, err := q.get("/location-analytics/countries/"+url.PathEscape(name), nil)
			return v, ifMissing(err, fail("COUNTRY_NOT_FOUND", "No visits recorded in this country. Use searchVisitedPlaces or listVisitedCountries for exact names.").with("name", name))
		},

		"getPeriodDigest":    periodDigest,
		"getStatistics":      periodStatistics,
		"getJourneyInsights": func(q *question) (any, error) { return q.get("/journey-insights", nil) },
		"getCoverageSummary": coverageSummary,

		"listTrips": func(q *question) (any, error) {
			status := q.oneOf("status", "UNPLANNED", "UPCOMING", "ACTIVE", "COMPLETED", "CANCELLED")
			return q.get("/trips", url.Values{"status": {status}})
		},
		"getTripDetails": tripDetails,
		"listTimelineLabels": func(q *question) (any, error) {
			p := q.days()
			if p.from.IsZero() != p.to.IsZero() {
				q.wrong("startDate", "startDate and endDate must be given together")
			}
			return q.get("/timeline-labels", p.in(url.Values{}))
		},
		"searchNotes": func(q *question) (any, error) {
			query := q.days().in(url.Values{"limit": {strconv.Itoa(q.limit("limit", 50, 200))}})
			q.circle("radiusMeters").in(query)
			return q.get("/notes/search", query)
		},
		"searchPhotos":       searchPhotos,
		"getWeather":         weather,
		"listGeofenceEvents": geofenceEvents,
		"getGpsStatus":       func(q *question) (any, error) { return q.get("/gps/points/status", nil) },
	}
}

func part(t *timeline, err error, of func() any) (any, error) {
	if err != nil {
		return nil, err
	}
	return of(), nil
}

// owner is whose timeline is asked for.
func (q *question) owner() (id uuid.UUID, err error) {
	target := q.text("targetUser")
	if q.oneOf("targetScope", "SELF", "FRIEND") != "FRIEND" || q.err != nil {
		return q.userID, q.err
	}
	friend, err := q.friend(target, timelineAccess)
	if err != nil {
		return id, err
	}
	return friend.ID, nil
}

func (q *question) timeline() (*timeline, error) {
	p := q.needDays()
	owner, err := q.owner()
	if err != nil {
		return nil, err
	}
	return store{q.db}.timeline(q.ctx, owner, p)
}

func stayStatistics(q *question) (any, error) {
	p, groupBy := q.needDays(), q.needOneOf("groupBy", "LOCATION_NAME", "CITY", "COUNTRY", "DAY", "WEEK", "MONTH")
	owner, err := q.owner()
	if err != nil {
		return nil, err
	}
	stats, err := store{q.db}.stayStats(q.ctx, owner, p, q.zone(), groupBy)
	for i := range stats {
		stats[i].Type = camelCase(groupBy)
	}
	return stats, err
}

func tripStatistics(q *question) (any, error) {
	p, groupBy := q.needDays(), q.needOneOf("groupBy", "MOVEMENT_TYPE", "ORIGIN_LOCATION_NAME", "DESTINATION_LOCATION_NAME", "DAY", "WEEK", "MONTH")
	owner, err := q.owner()
	if err != nil {
		return nil, err
	}
	var stats []tripStats
	switch groupBy {
	case "ORIGIN_LOCATION_NAME", "DESTINATION_LOCATION_NAME":
		t, err := store{q.db}.timeline(q.ctx, owner, p)
		if err != nil {
			return nil, err
		}
		stats = groupTrips(t.Trips, func(t *trip) string {
			if groupBy == "ORIGIN_LOCATION_NAME" {
				return orElse(t.Origin, "Unknown Origin")
			}
			return orElse(t.Destination, "Unknown Destination")
		})
	default:
		if stats, err = (store{q.db}).tripStats(q.ctx, owner, p, q.zone(), groupBy); err != nil {
			return nil, err
		}
	}
	for i := range stats {
		s := &stats[i]
		s.Type = camelCase(groupBy)
		if s.Duration > 0 {
			s.Speed = float64(s.Distance) * 3.6 / float64(s.Duration)
		}
	}
	return stats, nil
}

func orElse(text *string, other string) string {
	if text == nil {
		return other
	}
	return *text
}

// camelCase turns LOCATION_NAME into locationName.
func camelCase(name string) string {
	words := strings.Split(strings.ToLower(name), "_")
	for i, w := range words[1:] {
		words[i+1] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, "")
}

// searchTimeline finds days. The API checks the query, and the answer is made short.
func searchTimeline(q *question) (any, error) {
	const usual, most = 10, 20
	request := q.arguments
	if request == nil {
		request = map[string]jsontext.Value{}
	}
	limit, given := request["limit"]
	if !given || limit.Kind() == 'n' {
		request["limit"] = jsontext.Value(strconv.Itoa(usual))
	} else if n, err := strconv.Atoi(string(limit)); err == nil && (n < 1 || n > most) {
		return nil, &failure{"INVALID_TIMELINE_REQUEST", fmt.Sprintf("limit must be between 1 and %d", most), map[string]any{"field": "limit"}}
	}
	body, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	answer, err := q.ask("POST", "/timeline/search", nil, body)
	if p, ok := errors.AsType[*problem.Error](err); ok {
		if field, _ := p.Parameters["field"].(string); field != "" && !strings.Contains(p.Detail, field) {
			p.Detail += " (field: " + field + ")"
		}
	}
	if err != nil {
		return nil, err
	}
	var found foundDays
	if err := json.Unmarshal(answer, &found); err != nil {
		return nil, err
	}
	found.shorten()
	return found, nil
}

type foundDays struct {
	Days        []foundDay     `json:"days"`
	NextCursor  string         `json:"nextCursor,omitzero"`
	Sources     jsontext.Value `json:"sourceStatus"`
	Approximate bool           `json:"approximate"`
	Complete    bool           `json:"complete"`
	RetryCursor string         `json:"retryCursor,omitzero"`
	LimitDay    string         `json:"sourceLimitDay,omitzero"`
}

type foundDay struct {
	Date     string         `json:"date"`
	Counts   jsontext.Value `json:"counts"`
	Evidence []evidence     `json:"evidence"`
}

type evidence struct {
	Kind    string         `json:"kind"`
	ID      jsontext.Value `json:"id,omitzero"`
	AssetID string         `json:"assetId,omitzero"`
	Matched []string       `json:"matched,omitempty"`
	Start   string         `json:"startUtc,omitzero"`
	End     string         `json:"endUtc,omitzero"`
	Title   string         `json:"title,omitzero"`
	Snippet string         `json:"snippet,omitzero"`
	Metrics jsontext.Value `json:"metrics,omitzero"`
}

func (f *foundDays) shorten() {
	const mostPerKind, mostText = 3, 200
	for i := range f.Days {
		day, seen := &f.Days[i], map[string]int{}
		day.Evidence = slices.DeleteFunc(day.Evidence, func(e evidence) bool { seen[e.Kind]++; return seen[e.Kind] > mostPerKind })
		for i := range day.Evidence {
			e := &day.Evidence[i]
			if e.Kind == "PHOTO" {
				e.ID, _ = jsontext.AppendQuote(nil, e.AssetID)
				e.AssetID = ""
			} else {
				e.Title, _ = cut(e.Title, mostText)
			}
			e.Snippet, _ = cut(e.Snippet, mostText)
		}
	}
}

// cut returns the first characters of a text, and how many were left out.
func cut(text string, most int) (string, int) {
	if len(text) <= most {
		return text, 0
	}
	characters := []rune(text)
	if len(characters) <= most {
		return text, 0
	}
	return string(characters[:most]), len(characters) - most
}

func (q *question) place() (path string, missing *failure) {
	kind, id := strings.ToLower(q.needOneOf("type", "FAVORITE", "GEOCODING")), q.id("id")
	return "/places/" + kind + "/" + id, fail("PLACE_NOT_FOUND", "Place not found. Use searchVisitedPlaces to find a place's type and id.").with("type", kind).with("id", jsontext.Value(id))
}

func placeVisits(q *question) (any, error) {
	path, missing := q.place()
	page := q.whole("page")
	if page == nil {
		page = new(int64)
	}
	if *page < 0 {
		q.wrong("page", "page must be 0 or greater")
	}
	sortBy := map[string]string{"": "timestamp", "TIMESTAMP": "timestamp", "STAYDURATION": "stayDuration"}[q.oneOf("sortBy", "TIMESTAMP", "STAYDURATION")]
	direction := q.oneOf("sortDirection", "ASC", "DESC")
	if direction == "" {
		direction = "DESC"
	}
	v, err := q.get(path+"/visits", url.Values{"page": {strconv.FormatInt(*page, 10)}, "size": {strconv.Itoa(q.limit("size", 20, 100))}, "sortBy": {sortBy}, "sortDirection": {strings.ToLower(direction)}})
	return v, ifMissing(err, missing)
}

type limited struct {
	Items     []jsontext.Value `json:"items"`
	Total     int              `json:"totalCount"`
	Truncated bool             `json:"truncated"`
}

// longestFirst returns the cities or countries where most of the time was spent.
func (q *question) longestFirst(path string) (any, error) {
	limit := q.limit("limit", 100, 500)
	var all []jsontext.Value
	if err := q.read(path, nil, &all); err != nil {
		return nil, err
	}
	type place struct {
		Duration int64 `json:"totalDuration"`
		json     jsontext.Value
	}
	places := make([]place, len(all))
	for i, v := range all {
		if err := json.Unmarshal(v, &places[i]); err != nil {
			return nil, err
		}
		places[i].json = v
	}
	slices.SortStableFunc(places, func(a, b place) int { return int(min(max(b.Duration-a.Duration, -1), 1)) })
	first := limited{Items: []jsontext.Value{}, Total: len(places), Truncated: len(places) > limit}
	for _, p := range places[:min(limit, len(places))] {
		first.Items = append(first.Items, p.json)
	}
	return first, nil
}

// periodDigest leaves out the charts.
func periodDigest(q *question) (any, error) {
	year, month := q.whole("year"), q.whole("month")
	if year == nil || *year < 2000 || *year > 2100 {
		q.wrong("year", "year must be between 2000 and 2100")
		return nil, q.err
	}
	path, query := "/digests/yearly", url.Values{"year": {strconv.FormatInt(*year, 10)}}
	if month != nil {
		if *month < 1 || *month > 12 {
			q.wrong("month", "month must be between 1 and 12")
		}
		path = "/digests/monthly"
		query.Set("month", strconv.FormatInt(*month, 10))
	}
	var digest struct {
		Period     jsontext.Value `json:"period"`
		Metrics    jsontext.Value `json:"metrics"`
		Comparison jsontext.Value `json:"comparison"`
		Highlights jsontext.Value `json:"highlights"`
		TopPlaces  jsontext.Value `json:"topPlaces"`
		Milestones jsontext.Value `json:"milestones"`
	}
	err := q.read(path, query, &digest)
	return digest, err
}

// periodStatistics leaves out the charts as well, and puts the units into the names.
func periodStatistics(q *question) (any, error) {
	var s struct {
		Distance   jsontext.Value `json:"totalDistanceMeters"`
		TimeMoving jsontext.Value `json:"timeMoving"`
		PerDay     jsontext.Value `json:"dailyAverageDistanceMeters"`
		Unique     jsontext.Value `json:"uniqueLocationsCount"`
		Speed      jsontext.Value `json:"averageSpeed"`
		MostActive jsontext.Value `json:"mostActiveDay"`
		Places     jsontext.Value `json:"places"`
		Routes     jsontext.Value `json:"routes"`
	}
	err := q.read("/statistics", q.needDays().in(url.Values{}), &s)
	return map[string]jsontext.Value{"totalDistanceMeters": s.Distance, "timeMovingSeconds": s.TimeMoving, "dailyAverageDistanceMeters": s.PerDay, "uniqueLocationsCount": s.Unique,
		"averageSpeedKmh": s.Speed, "mostActiveDay": s.MostActive, "topPlaces": s.Places, "routes": s.Routes}, err
}

func coverageSummary(q *question) (any, error) {
	grid := q.whole("gridMeters")
	query := url.Values{}
	if grid != nil {
		query.Set("grid", strconv.FormatInt(*grid, 10))
	}
	v, err := q.get("/coverage/summary", query)
	if p, ok := errors.AsType[*problem.Error](err); ok {
		switch p.Code {
		case "COVERAGE_DISABLED":
			err = fail(p.Code, "Coverage is not enabled for this user. It can be turned on in GeoPulse's Coverage page.")
		case "COVERAGE_REBUILDING":
			err = fail(p.Code, "Coverage is being rebuilt, so the explored area is not available yet. GeoPulse's Coverage page shows the progress; try again when it has finished.")
		case "UNSUPPORTED_COVERAGE_GRID":
			err = invalid("gridMeters", "Unsupported grid size. Use 20, 50, 250, 1000, 5000, 20000 or 40000.").with("gridMeters", *grid)
		}
	}
	return v, err
}

func tripDetails(q *question) (any, error) {
	id := q.id("tripId")
	path := "/trips/" + id
	var details struct {
		Trip    jsontext.Value `json:"trip"`
		Summary jsontext.Value `json:"summary"`
		Stops   jsontext.Value `json:"planItems"`
	}
	var err error
	for _, part := range []struct {
		path string
		to   *jsontext.Value
	}{{"", &details.Trip}, {"/summary", &details.Summary}, {"/plan-items", &details.Stops}} {
		if *part.to, err = q.get(path+part.path, nil); err != nil {
			return nil, ifMissing(err, fail("TRIP_NOT_FOUND", "Trip not found. Use listTrips to find trip ids.").with("tripId", jsontext.Value(id)))
		}
	}
	return details, nil
}

// in adds the circle to a query, if there is one.
func (c *circle) in(v url.Values) {
	if c != nil {
		v.Set("latitude", format(c.latitude))
		v.Set("longitude", format(c.longitude))
		v.Set("radiusMeters", format(c.radius))
	}
}

func format(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

func searchPhotos(q *question) (any, error) {
	query := q.needDays().in(url.Values{"limit": {strconv.Itoa(q.limit("limit", 50, 200))}, "city": {q.text("city")}, "country": {q.text("country")}})
	q.circle("radiusMeters").in(query)
	var immich struct {
		Enabled bool `json:"enabled"`
	}
	if err := q.read("/integrations/immich", nil, &immich); err != nil {
		return nil, err
	}
	if !immich.Enabled { // else the model would believe that no photos were taken
		return nil, fail("IMMICH_NOT_CONFIGURED", "Immich is not connected for this user. It can be set up in GeoPulse's profile settings.")
	}
	var found struct {
		Photos    []map[string]jsontext.Value `json:"photos"`
		Total     int                         `json:"totalCount"`
		Truncated bool                        `json:"truncated,omitzero"`
	}
	err := q.read("/integrations/immich/photos/search", query, &found)
	for _, photo := range found.Photos { // these addresses need the session of the user
		delete(photo, "thumbnailUrl")
		delete(photo, "previewUrl")
		delete(photo, "downloadUrl")
	}
	return found, err
}

func weather(q *question) (any, error) {
	const kmPerDegree = 111.32
	query, limit := q.needDays().in(url.Values{}), q.limit("limit", 100, 500)
	if c := q.circle("radiusKm"); c != nil {
		north := c.radius / kmPerDegree
		east := c.radius / (kmPerDegree * max(math.Cos(c.latitude*math.Pi/180), 0.01))
		query.Set("minLat", format(max(c.latitude-north, -90)))
		query.Set("maxLat", format(min(c.latitude+north, 90)))
		query.Set("minLon", format(max(c.longitude-east, -180)))
		query.Set("maxLon", format(min(c.longitude+east, 180)))
	}
	var found struct {
		Enabled     bool             `json:"enabled"`
		Configured  bool             `json:"configured"`
		Provider    jsontext.Value   `json:"provider"`
		Attribution jsontext.Value   `json:"attributionUrl"`
		Units       jsontext.Value   `json:"units"`
		Samples     []jsontext.Value `json:"samples"`
	}
	if err := q.read("/weather/samples", query, &found); err != nil {
		return nil, err
	}
	if !found.Enabled || !found.Configured {
		return nil, fail("WEATHER_NOT_CONFIGURED", "The weather integration is not enabled on this GeoPulse server.")
	}
	return map[string]any{"provider": found.Provider, "attributionUrl": found.Attribution, "units": found.Units,
		"samples": spread(found.Samples, limit), "totalSamples": len(found.Samples), "thinned": len(found.Samples) > limit}, nil
}

// spread picks items from all of the list, with the first and the last one.
func spread[T any](items []T, most int) []T {
	if len(items) <= most {
		return append([]T{}, items...)
	}
	if most == 1 {
		return items[:1]
	}
	picked := make([]T, most)
	for i := range picked {
		picked[i] = items[int(math.Round(float64(i)*float64(len(items)-1)/float64(most-1)))]
	}
	return picked
}

func geofenceEvents(q *question) (any, error) {
	query := q.days().in(url.Values{"size": {strconv.Itoa(q.limit("limit", 25, 200))}, "eventTypes": {q.oneOf("eventType", "ENTER", "LEAVE")}})
	if strings.EqualFold(q.text("unreadOnly"), "true") {
		query.Set("unreadOnly", "true")
	}
	return q.get("/geofences/events", query)
}
