package search

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

type happened struct {
	ID             int64
	Start          time.Time
	End            *time.Time
	Title, Snippet *string
	Lat, Lon       *float64
	Seconds        *int64
	Meters         *int64
	Temperature    *float64
	Rain, Snowfall *float64
	WeatherCode    *int
}

// evidence loads what happened on some days, the latest first, with what fits the query before the rest.
func (s store) evidence(ctx context.Context, q *Query, zone *time.Location, days []date, weather bool) ([]Day, error) {
	st := s.statement(q, zone, days[len(days)-1], days[0].plus(1))
	calendar := st.calendar(days, zone)
	tables := []table{stays, trips, notes, labels}
	if weather {
		tables = append(tables, samples)
	}
	var parts []string
	for _, t := range tables {
		columns := t.columns
		if t.kind == aSample {
			columns = st.weatherTitle() + columns
		}
		// Joining the days first lets every table use its index for the time of each day.
		overlaps := t.start + ` >= d.start_utc`
		if t.end != "" {
			overlaps = t.end + ` > d.start_utc`
		}
		parts = append(parts, fmt.Sprintf(`SELECT d.day, d.start_utc, d.end_utc, '%s', %d, s.id, %s, %s, %s FROM %s`, t.kind, t.most, t.period(), st.flags(t), columns,
			st.from(t, ` JOIN days d ON `+t.start+` < d.end_utc AND `+overlaps)))
	}
	// Without a filter for the weather, the sample of a day is the one with the most rain or snow, or the warmest.
	st.args["notable"] = q.Weather == nil
	rows, err := s.db.Query(ctx, `WITH days(day, start_utc, end_utc) AS (`+calendar+`),
		events(day, start_utc, end_utc, kind, most, id, start_at, end_at, flags, title, snippet, lat, lon, seconds, meters, temperature, rain, snowfall, weather_code)
			AS (`+strings.Join(parts, " UNION ALL ")+`),
		daily AS (
			SELECT e.*, greatest(e.start_at, e.start_utc) AS clipped_start,
				CASE WHEN e.seconds = 0 THEN e.start_at WHEN e.end_at IS NOT NULL THEN least(e.end_at, e.end_utc) END AS clipped_end,
				count(*) OVER of_kind AS total,
				min(e.id) FILTER (WHERE (e.flags & `+fmt.Sprint(hasText)+`) <> 0) OVER of_kind AS for_text,
				min(e.id) FILTER (WHERE (e.flags & ~`+fmt.Sprint(hasText)+`) <> 0) OVER of_kind AS for_rest
			FROM events e WINDOW of_kind AS (PARTITION BY e.day, e.kind)),
		ranked AS (
			SELECT *, row_number() OVER (PARTITION BY day, kind ORDER BY coalesce(id = for_text OR id = for_rest, false) DESC, flags <> 0 DESC,
				CASE WHEN @notable AND kind = 'WEATHER' THEN coalesce(rain, 0) + coalesce(snowfall, 0) END DESC NULLS LAST,
				CASE WHEN @notable AND kind = 'WEATHER' THEN temperature END DESC NULLS LAST, start_at, id) AS rank
			FROM daily)
		SELECT day, kind, flags, total, total > most, id, clipped_start, clipped_end, title, snippet, lat, lon, seconds, meters, temperature, rain, snowfall, weather_code
		FROM ranked WHERE rank <= most ORDER BY day DESC, kind, rank`, st.args)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := make([]Day, len(days))
	for i, d := range days {
		found[i] = Day{Date: d, Start: d.start(zone), End: d.plus(1).start(zone), Evidence: []Evidence{}, HasMore: map[kind]bool{}}
	}
	for rows.Next() {
		var d date
		var k kind
		var flags int
		var total int64
		var more bool
		var h happened
		if err := rows.Scan(&d.time, &k, &flags, &total, &more, &h.ID, &h.Start, &h.End, &h.Title, &h.Snippet, &h.Lat, &h.Lon, &h.Seconds, &h.Meters,
			&h.Temperature, &h.Rain, &h.Snowfall, &h.WeatherCode); err != nil {
			return nil, err
		}
		day := &found[slices.Index(days, d)]
		day.Evidence = append(day.Evidence, h.evidence(k, q.matched(flags)))
		if more {
			day.HasMore[k] = true
		}
		switch k {
		case aStay:
			day.Counts.Stays = total
		case aTrip:
			day.Counts.Trips = total
		case aNote:
			day.Counts.Notes = total
		}
	}
	return found, rows.Err()
}

func (h *happened) evidence(k kind, matched []string) Evidence {
	e := Evidence{Kind: k, ID: &h.ID, Matched: matched, Start: h.Start, End: h.End, Title: h.Title, Snippet: h.Snippet, Latitude: h.Lat, Longitude: h.Lon}
	m := Metrics{Seconds: h.Seconds, Meters: h.Meters, Temperature: h.Temperature, Rain: h.Rain, Snowfall: h.Snowfall, WeatherCode: h.WeatherCode}
	if h.Seconds != nil && h.End != nil {
		m.ClippedSeconds = new(int64(h.End.Sub(h.Start) / time.Second))
	}
	if m != (Metrics{}) {
		e.Metrics = &m
	}
	return e
}

// matched names the parts of the query that flags stand for.
func (q *Query) matched(flags int) []string {
	names := []string{}
	for _, part := range []struct {
		flag  int
		asked bool
		name  string
	}{{hasText, true, "text"}, {hasStay, q.Places != nil, "places"}, {hasStay, q.Stay != nil, "stay"}, {hasTrip, true, "trip"},
		{hasLabel, true, "labelIds"}, {hasNote, true, "hasNote"}, {hasWeather, true, "weather"}} {
		if flags&part.flag != 0 && part.asked {
			names = append(names, part.name)
		}
	}
	return names
}
