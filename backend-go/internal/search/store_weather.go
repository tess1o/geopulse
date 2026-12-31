package search

import (
	"fmt"
	"slices"
	"strings"
)

var weatherIs = map[condition]string{
	sunny:        `s.weather_code IN (0, 1)`,
	partlyCloudy: `s.weather_code = 2`,
	cloudy:       `s.weather_code = 3`,
	rain:         `(s.rain > 0 OR s.weather_code IN (51, 53, 55, 56, 57, 61, 63, 65, 66, 67, 80, 81, 82))`,
	snow:         `(s.snowfall > 0 OR s.weather_code IN (71, 73, 75, 77, 85, 86))`,
}

func (c condition) sky() bool { return c == sunny || c == partlyCloudy || c == cloudy }

func (st *statement) asksForSky() bool { return slices.ContainsFunc(st.conditions(), condition.sky) }

// sun tells whether the sun was above the horizon at the place and time of a sample, from a simple formula for its position: some minutes
// around sunrise and sunset may be wrong. OFFSET 0 keeps PostgreSQL from calculating it again wherever it is used.
const sun = ` CROSS JOIN LATERAL (
	SELECT sin(radians(s.requested_latitude)) * sin(declination)
		+ cos(radians(s.requested_latitude)) * cos(declination) * cos(hour_angle) > sin(radians(-0.833)) AS up
	FROM (
		SELECT asin(sin(obliquity) * sin(longitude)) AS declination,
			radians(15 * (18.697374558 + 24.06570982441908 * days) + s.requested_longitude)
				- atan2(cos(obliquity) * sin(longitude), cos(longitude)) AS hour_angle
		FROM (
			SELECT days, radians(23.439 - 0.00000036 * days) AS obliquity,
				radians(280.459 + 0.98564736 * days + 1.915 * sin(anomaly) + 0.020 * sin(2 * anomaly)) AS longitude
			FROM (
				SELECT days, radians(357.529 + 0.98560028 * days) AS anomaly
				FROM (SELECT extract(epoch FROM s.observed_at)::float8 / 86400 - 10957.5 AS days) epoch
				OFFSET 0) mean) ecliptic) equatorial
	OFFSET 0) sun`

// weatherOnDays finds days with the weather of the query. Rain and snow need one sample within the temperatures. A sky needs most of the samples
// by daylight, and one of them within the temperatures.
func (st *statement) weatherOnDays(changes bool) string {
	var matches []string
	precipitation := false
	for i, c := range st.conditions() {
		if !c.sky() {
			precipitation = true
			continue
		}
		matches = append(matches, fmt.Sprintf(`(count(*) FILTER (WHERE (flags & %d) <> 0) * 2 > count(*) FILTER (WHERE (flags & %d) <> 0)
			AND bool_or((flags & %d) = %[3]d))`, firstSky<<i, daylight, firstSky<<i|warmEnough))
	}
	if precipitation {
		matches = append(matches, fmt.Sprintf(`bool_or((flags & %d) <> 0)`, rainOrSnow))
	}
	if len(matches) == 0 {
		matches = append(matches, fmt.Sprintf(`bool_or((flags & %d) <> 0)`, warmEnough))
	}
	return fmt.Sprintf(`SELECT day, CASE WHEN %s THEN %d ELSE 0 END AS flags FROM (%s) samples GROUP BY day`,
		strings.Join(matches, " OR "), hasWeather, st.onDays(samples, changes))
}

func (st *statement) sampleFlags() string {
	warm := st.temperatures()
	flags := `0` + when(warmEnough, warm)
	var wet []string
	for i, c := range st.conditions() {
		if c.sky() {
			flags += when(firstSky<<i, `sun.up AND `+weatherIs[c])
		} else {
			wet = append(wet, weatherIs[c])
		}
	}
	if len(wet) > 0 {
		flags += when(rainOrSnow, `(`+strings.Join(wet, " OR ")+`) AND `+warm)
	}
	if st.asksForSky() {
		flags += when(daylight, `sun.up`)
	}
	return flags
}

func (st *statement) temperatures() string {
	var conditions []string
	if t := st.Weather.MinTemp; t != nil {
		st.args["minTemp"] = *t
		conditions = append(conditions, `s.temperature >= @minTemp::float8`)
	}
	if t := st.Weather.MaxTemp; t != nil {
		st.args["maxTemp"] = *t
		conditions = append(conditions, `s.temperature <= @maxTemp::float8`)
	}
	if conditions == nil {
		return `true`
	}
	return strings.Join(conditions, " AND ")
}

// witness is the condition for a sample that shows why its day has the weather c, by the rules of weatherOnDays. The day is d.
func witness(c condition) string {
	if !c.sky() {
		return weatherIs[c]
	}
	return `(sun.up AND ` + weatherIs[c] + ` AND count(*) FILTER (WHERE sun.up AND ` + weatherIs[c] + `) OVER (PARTITION BY d.day) * 2
		> count(*) FILTER (WHERE sun.up) OVER (PARTITION BY d.day))`
}

func (st *statement) weatherWitness() string {
	if st.Weather == nil {
		return ""
	}
	var any []string
	for _, c := range st.conditions() {
		any = append(any, witness(c))
	}
	if any == nil {
		return st.temperatures()
	}
	return `(` + strings.Join(any, " OR ") + `) AND ` + st.temperatures()
}

// weatherTitle names the condition for which a sample counts: one with rain and snow is called what was asked for.
func (st *statement) weatherTitle() string {
	if st.conditions() == nil {
		return `NULL::text`
	}
	title := `CASE`
	for _, c := range st.conditions() {
		title += ` WHEN ` + witness(c) + ` AND ` + st.temperatures() + ` THEN '` + string(c) + `'`
	}
	return title + ` END`
}
