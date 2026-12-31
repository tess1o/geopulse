package search

import (
	"context"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/geocode"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

type store struct {
	db     pg.DB
	userID uuid.UUID
}

func (s store) timezone(ctx context.Context) (string, error) {
	var name string
	err := s.db.QueryRow(ctx, `SELECT coalesce(timezone, '') FROM users WHERE id = @user`, pg.Args{"user": s.userID}).Scan(&name)
	return name, err
}

// begin is when the timeline begins, or nil when it is empty.
func (s store) begin(ctx context.Context) (first *time.Time, err error) {
	err = s.db.QueryRow(ctx, `SELECT least(
		(SELECT min(timestamp) FROM timeline_stays WHERE user_id = @user),
		(SELECT min(timestamp) FROM timeline_trips WHERE user_id = @user),
		(SELECT min(event_time) FROM timeline_notes WHERE user_id = @user AND deleted_at IS NULL))`, pg.Args{"user": s.userID}).Scan(&first)
	return first, err
}

func (s store) hasLabels(ctx context.Context, ids []int64) (bool, error) {
	return s.hasAll(ctx, ids, `SELECT count(*) FROM timeline_labels WHERE id = ANY(@ids) AND user_id = @user`)
}

func (s store) hasFavorites(ctx context.Context, ids []int64) (bool, error) {
	return s.hasAll(ctx, ids, `SELECT count(*) FROM favorite_locations WHERE id = ANY(@ids) AND user_id = @user`)
}

func (s store) seesAddresses(ctx context.Context, ids []int64) (bool, error) {
	return s.hasAll(ctx, ids, `SELECT count(*) FROM reverse_geocoding_location g WHERE g.id = ANY(@ids) AND `+geocode.VisibleResult)
}

func (s store) hasAll(ctx context.Context, ids []int64, sql string) (bool, error) {
	var n int
	err := s.db.QueryRow(ctx, sql, pg.Args{"ids": ids, "user": s.userID}).Scan(&n)
	return n == len(ids), err
}

// What a stay, trip, note, label or weather sample says about its day. A day matches when together they have all flags that are needed.
const (
	isDay = 1 << iota // days without a stay, trip or note are not found
	hasText
	hasStay
	hasTrip
	hasLabel
	hasNote
	hasWeather
)

// And what one weather sample says, before the samples of a day are counted.
const (
	rainOrSnow = 1 << iota
	warmEnough // and not too warm
	daylight
	firstSky
)

// table is where things that happened are stored.
type table struct {
	kind       kind
	name       string
	start, end string // no end for what has no duration
	columns    string // of the evidence, see below
	makesDay   bool
	most       int // so many are shown of a day
}

func lasting(seconds string) string {
	return `greatest(s.timestamp + make_interval(secs => ` + seconds + `), s.timestamp + interval '1 microsecond')`
}

// title, snippet, lat, lon, seconds, meters, temperature, rain, snowfall, weather_code
var (
	stays = table{aStay, "timeline_stays", "s.timestamp", lasting("s.stay_duration"), `coalesce(s.visit_name, s.location_name), NULL,
		st_y(s.location), st_x(s.location), s.stay_duration, NULL::bigint, NULL::float8, NULL::float8, NULL::float8, NULL::int`, true, 5}
	trips = table{aTrip, "timeline_trips", "s.timestamp", lasting("s.trip_duration"), `s.movement_type, NULL,
		st_y(s.start_point), st_x(s.start_point), s.trip_duration, s.distance_meters, NULL, NULL, NULL, NULL`, true, 5}
	notes = table{aNote, "timeline_notes", "s.event_time", "", `s.title, s.snippet,
		st_y(s.location), st_x(s.location), NULL, NULL, NULL, NULL, NULL, NULL`, true, 3}
	labels  = table{aLabel, "timeline_labels", "s.start_time", "coalesce(s.end_time, @to)", `s.name, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL`, false, 5}
	samples = table{aSample, "weather_samples", "s.observed_at", "", `, NULL, s.requested_latitude, s.requested_longitude, NULL, NULL,
		s.temperature, s.rain, s.snowfall, s.weather_code`, false, 1}  // the title comes before it
)

// statement is a search that is being written.
type statement struct {
	*Query
	args pg.Args
}

func (s store) statement(q *Query, zone *time.Location, from, to date) *statement {
	st := &statement{q, pg.Args{"user": s.userID, "from": from.start(zone), "to": to.start(zone)}}
	if q.Text != nil {
		st.args["text"] = "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(*q.Text) + "%"
	}
	return st
}

// days finds the latest days that match, from one to before another. onlyOn restricts them unless it is nil.
func (s store) days(ctx context.Context, q *Query, local *time.Location, from, before date, limit int, onlyOn []date) ([]date, error) {
	st := s.statement(q, local, from, before)
	st.args["zone"], st.args["limit"] = zone.ForPostgres(local), limit

	changes := midnightChanges(local, from, before)
	var with string
	var filters []string
	if len(changes) > 0 {
		with = `WITH changes(day, start_utc, end_utc) AS (` + st.calendar(changes, local) + `) `
		st.args["fromDay"], st.args["beforeDay"] = from.time, before.time
		filters = append(filters, `day >= @fromDay::date AND day < @beforeDay::date`)
	}
	if onlyOn != nil {
		st.args["onlyOn"] = times(onlyOn)
		filters = append(filters, `day = ANY(@onlyOn::date[])`)
	}
	where := ""
	if len(filters) > 0 {
		where = ` WHERE ` + strings.Join(filters, " AND ")
	}

	parts := []string{st.onDays(stays, len(changes) > 0), st.onDays(trips, len(changes) > 0), st.onDays(notes, len(changes) > 0)}
	if q.Text != nil || q.LabelIDs != nil {
		parts = append(parts, st.onDays(labels, len(changes) > 0))
	}
	if q.Weather != nil {
		parts = append(parts, st.weatherOnDays(len(changes) > 0))
	}
	needed := isDay
	for flag, needs := range map[int]bool{hasText: q.Text != nil, hasStay: q.Places != nil || q.Stay != nil, hasTrip: q.Trip != nil,
		hasLabel: q.LabelIDs != nil, hasNote: q.HasNote != nil && *q.HasNote, hasWeather: q.Weather != nil} {
		if needs {
			needed |= flag
		}
	}
	having := fmt.Sprintf(`(bit_or(flags) & %d) = %[1]d`, needed)
	if q.HasNote != nil && !*q.HasNote {
		having += fmt.Sprintf(` AND (bit_or(flags) & %d) = 0`, hasNote)
	}
	rows, err := s.db.Query(ctx, with+`SELECT day FROM (`+strings.Join(parts, " UNION ALL ")+`) parts`+where+`
		GROUP BY day HAVING `+having+` ORDER BY day DESC LIMIT @limit`, st.args)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (d date, err error) {
		err = row.Scan(&d.time)
		return d, err
	})
}

func times(days []date) []time.Time {
	all := make([]time.Time, len(days))
	for i, d := range days {
		all[i] = d.time
	}
	return all
}

// calendar is a table of days with their beginning and end.
func (st *statement) calendar(days []date, zone *time.Location) string {
	starts, ends := make([]time.Time, len(days)), make([]time.Time, len(days))
	for i, d := range days {
		starts[i], ends[i] = d.start(zone), d.plus(1).start(zone)
	}
	st.args["days"], st.args["starts"], st.args["ends"] = times(days), starts, ends
	return `SELECT * FROM unnest(@days::date[], @starts::timestamptz[], @ends::timestamptz[])`
}

// onDays gives the flags of everything in a table to the days it touches. Each table is read once, also when nothing matches.
func (st *statement) onDays(t table, changes bool) string {
	days := `SELECT (r.start_at AT TIME ZONE @zone::text)::date AS day`
	begins := `r.start_at >= c.start_utc`
	if t.end != "" {
		days = `SELECT d::date AS day FROM generate_series(date_trunc('day', greatest(r.start_at, @from) AT TIME ZONE @zone::text),
			date_trunc('day', (least(r.end_at, @to) - interval '1 microsecond') AT TIME ZONE @zone::text), interval '1 day') d`
		begins = `r.end_at > c.start_utc`
	}
	if changes {
		days = `SELECT day FROM (` + days + `) usual WHERE day NOT IN (SELECT day FROM changes)
			UNION ALL SELECT c.day FROM changes c WHERE c.start_utc < c.end_utc AND r.start_at < c.end_utc AND ` + begins
	}
	flags := st.flags(t)
	if t.kind == aSample {
		flags = st.sampleFlags()
	} else if t.makesDay {
		flags += fmt.Sprintf(` + %d`, isDay)
	}
	if t.kind == aNote && st.HasNote != nil && !*st.HasNote { // then flags does not have it
		flags += fmt.Sprintf(` + %d`, hasNote)
	}
	sql := `SELECT dates.day, r.flags FROM (SELECT ` + t.period() + `, ` + flags + ` AS flags FROM ` + st.from(t) + `) r CROSS JOIN LATERAL (` + days + `) dates`
	if !t.makesDay {
		sql += ` WHERE r.flags <> 0`
	}
	return sql
}

func (t table) period() string {
	if t.end == "" {
		return t.start + ` AS start_at, NULL::timestamptz AS end_at`
	}
	return t.start + ` AS start_at, ` + t.end + ` AS end_at`
}

// from is the table with what it is joined with, limited to the period.
func (st *statement) from(t table, joins ...string) string {
	sql := t.name + ` s`
	if t.kind == aStay && (st.Text != nil || st.Places != nil) {
		sql += ` LEFT JOIN favorite_locations f ON s.favorite_id = f.id AND f.user_id = @user
			LEFT JOIN reverse_geocoding_location g ON s.geocoding_id = g.id AND (g.user_id IS NULL OR g.user_id = @user)`
	}
	if t.kind == aSample && st.asksForSky() {
		sql += sun
	}
	sql += strings.Join(joins, "")
	begins := t.start + ` >= @from`
	if t.end != "" {
		begins = t.end + ` > @from`
	}
	sql += ` WHERE s.user_id = @user AND ` + t.start + ` < @to AND ` + begins
	if t.kind == aNote {
		sql += ` AND s.deleted_at IS NULL`
	}
	return sql
}

// flags tells which parts of the query something fits.
func (st *statement) flags(t table) string {
	flags := "0"
	if st.Text != nil {
		switch t.kind {
		case aStay:
			flags += when(hasText, `s.location_name ILIKE @text OR s.visit_name ILIKE @text OR f.name ILIKE @text
				OR `+cityOf+` ILIKE @text OR `+countryOf+` ILIKE @text`)
		case aNote:
			flags += when(hasText, `s.title ILIKE @text OR s.content_markdown ILIKE @text`)
		case aLabel:
			flags += when(hasText, `s.name ILIKE @text`)
		}
	}
	switch t.kind {
	case aStay:
		flags += when(hasStay, st.stay())
	case aTrip:
		flags += when(hasTrip, st.trip())
	case aNote:
		if st.HasNote != nil && *st.HasNote {
			flags += when(hasNote, `true`)
		}
	case aLabel:
		if st.LabelIDs != nil {
			st.args["labels"] = []int64(st.LabelIDs)
			flags += when(hasLabel, `s.id = ANY(@labels)`)
		}
	case aSample:
		flags += when(hasWeather, st.weatherWitness())
	}
	return flags
}

func when(flag int, condition string) string {
	if condition == "" {
		return ""
	}
	return fmt.Sprintf(` + CASE WHEN %s THEN %d ELSE 0 END`, condition, flag)
}

const (
	cityOf    = `coalesce(f.city, g.city)`
	countryOf = `coalesce(f.country, g.country)`
)

func (st *statement) stay() string {
	var conditions []string
	if st.Places != nil {
		var places []string
		for i, p := range st.Places {
			places = append(places, st.place(p, fmt.Sprint("place", i)))
		}
		conditions = append(conditions, `(`+strings.Join(places, " OR ")+`)`)
	}
	if st.Stay != nil {
		conditions = append(conditions, least(st.args, "s.stay_duration", "minStay", st.Stay.MinSeconds)...)
	}
	return strings.Join(conditions, " AND ")
}

func (st *statement) place(p Place, name string) string {
	if hasZero(p.Name) || hasZero(p.Country) {
		return `false`
	}
	switch p.Type {
	case favorite:
		st.args[name] = p.ID
		return `f.id = @` + name
	case geocoding:
		st.args[name] = p.ID
		return `g.id = @` + name
	case country:
		st.args[name] = p.Name
		return `lower(` + countryOf + `) = lower(@` + name + `::text)`
	}
	st.args[name] = p.Name
	condition := `lower(` + cityOf + `) = lower(@` + name + `::text)`
	if p.Country != "" {
		st.args[name+"Country"] = p.Country
		condition += ` AND lower(` + countryOf + `) = lower(@` + name + `Country::text)`
	}
	return `(` + condition + `)`
}

// hasZero is for texts PostgreSQL cannot have, so nothing is equal to them.
func hasZero(text string) bool { return strings.ContainsRune(text, 0) }

func (st *statement) trip() string {
	if st.Trip == nil {
		return ""
	}
	var conditions []string
	if st.Trip.Types != nil {
		st.args["types"] = []tripType(st.Trip.Types)
		conditions = append(conditions, `s.movement_type = ANY(@types::text[])`)
	}
	conditions = append(conditions, least(st.args, "s.trip_duration", "minTrip", st.Trip.MinSeconds)...)
	conditions = append(conditions, least(st.args, "s.distance_meters", "minMeters", st.Trip.MinMeters)...)
	return strings.Join(conditions, " AND ")
}

func least(args pg.Args, column, name string, value *int64) []string {
	if value == nil {
		return nil
	}
	args[name] = *value
	return []string{column + ` >= @` + name + `::bigint`}
}
