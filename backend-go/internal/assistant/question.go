package assistant

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// question is one use of a tool. The methods that read arguments keep the first mistake in err, and nothing is looked up
// after that, so a tool can read all its arguments before anybody asks.
type question struct {
	*Service
	ctx       context.Context
	userID    uuid.UUID
	raw       jsontext.Value
	arguments map[string]jsontext.Value
	err       error
}

func (q *question) wrong(argument, message string) {
	if q.err == nil {
		q.err = invalid(argument, message)
	}
}

// text returns "" when the argument is missing. Models sometimes send a number as text and the other way round.
func (q *question) text(name string) string {
	switch v := q.arguments[name]; v.Kind() {
	case '"':
		text, _ := jsontext.AppendUnquote(nil, v)
		return strings.TrimSpace(string(text))
	case '0', 't', 'f':
		return string(v)
	case '{', '[':
		q.wrong(name, name+" must be a single value")
	}
	return ""
}

func (q *question) needText(name string) string {
	text := q.text(name)
	if text == "" {
		q.wrong(name, name+" is required")
	}
	return text
}

// oneOf returns the value in capitals.
func (q *question) oneOf(name string, allowed ...string) string {
	value := strings.ToUpper(q.text(name))
	if value != "" && !slices.Contains(allowed, value) {
		list := "[" + strings.Join(allowed, ", ") + "]"
		if q.err == nil {
			q.err = invalid(name, name+" must be one of "+list).with("allowed", allowed)
		}
	}
	return value
}

func (q *question) needOneOf(name string, allowed ...string) string {
	value := q.oneOf(name, allowed...)
	if value == "" {
		q.wrong(name, name+" is required: "+strings.Join(allowed, ", "))
	}
	return value
}

func (q *question) whole(name string) *int64 {
	text := q.text(name)
	if text == "" {
		return nil
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		q.wrong(name, name+" must be a whole number")
	}
	return &n
}

func (q *question) id(name string) string {
	id := q.whole(name)
	if id == nil {
		q.wrong(name, name+" is required")
		return ""
	}
	return strconv.FormatInt(*id, 10)
}

// limit returns usual when the argument is missing, and never more than most.
func (q *question) limit(name string, usual, most int) int {
	n := q.whole(name)
	if n == nil {
		return usual
	}
	return int(min(max(*n, 1), int64(most)))
}

func (q *question) number(name string) *float64 {
	text := q.text(name)
	if text == "" {
		return nil
	}
	n, err := strconv.ParseFloat(text, 64)
	if err != nil {
		q.wrong(name, name+" must be a number")
	}
	return &n
}

type circle struct{ latitude, longitude, radius float64 }

// circle returns nil when none is given.
func (q *question) circle(radiusName string) *circle {
	latitude, longitude, radius := q.number("latitude"), q.number("longitude"), q.number(radiusName)
	if latitude == nil && longitude == nil && radius == nil {
		return nil
	}
	if latitude == nil || longitude == nil || radius == nil {
		q.wrong(radiusName, "latitude, longitude and "+radiusName+" must be given together")
		return nil
	}
	c := &circle{*latitude, *longitude, *radius}
	if !(c.latitude >= -90 && c.latitude <= 90 && c.longitude >= -180 && c.longitude <= 180 && c.radius > 0) { // also not NaN
		q.wrong(radiusName, "latitude must be -90..90, longitude -180..180 and "+radiusName+" positive")
	}
	return c
}

// day returns the zero time when the argument is missing.
func (q *question) day(name string, zone *time.Location) time.Time {
	text := q.text(name)
	if text == "" {
		return time.Time{}
	}
	day, err := time.ParseInLocation(time.DateOnly, text, zone)
	if err != nil {
		q.wrong(name, name+" must use YYYY-MM-DD format")
	}
	return day
}

func (q *question) zone() *time.Location {
	zone, err := q.users.Zone(q.ctx, q.userID)
	if err != nil {
		if q.err == nil {
			q.err = err
		}
		return time.UTC
	}
	return zone
}

// days reads startDate and endDate, which are whole days where the user lives. What is not given is zero.
func (q *question) days() period {
	zone := q.zone()
	p := period{q.day("startDate", zone), q.day("endDate", zone)}
	if !p.from.IsZero() && !p.to.IsZero() && p.from.After(p.to) {
		q.wrong("startDate", "startDate must not be after endDate")
	}
	if !p.to.IsZero() {
		p.to = p.to.AddDate(0, 0, 1)
	}
	return p
}

func (q *question) needDays() period {
	p := q.days()
	if p.from.IsZero() {
		q.wrong("startDate", "startDate is required (YYYY-MM-DD)")
	}
	if p.to.IsZero() {
		q.wrong("endDate", "endDate is required (YYYY-MM-DD)")
	}
	return p
}

// in adds the period to a query. The API counts the end, so that is the last moment of the day.
func (p period) in(v url.Values) url.Values {
	if !p.from.IsZero() {
		v.Set("from", p.from.UTC().Format(time.RFC3339Nano))
	}
	if !p.to.IsZero() {
		v.Set("to", p.to.Add(-time.Millisecond).UTC().Format(time.RFC3339Nano))
	}
	return v
}

// get asks the API, unless an argument is wrong.
func (q *question) get(path string, query url.Values) (jsontext.Value, error) {
	return q.ask("GET", path, query, nil)
}

func (q *question) ask(method, path string, query url.Values, body []byte) (jsontext.Value, error) {
	if q.err != nil {
		return nil, q.err
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	answer, err := q.api.Ask(q.ctx, q.userID, method, path, body)
	if err == nil && len(answer) == 0 { // 204 No Content
		return jsontext.Value("null"), nil
	}
	return answer, err
}

// read is like get, for an answer of which only a part is used.
func (q *question) read(path string, query url.Values, v any) error {
	answer, err := q.get(path, query)
	if err != nil {
		return err
	}
	return json.Unmarshal(answer, v)
}

// ifMissing replaces the error about something that does not exist with one that tells the model what to do.
func ifMissing(err error, f *failure) error {
	if p, ok := errors.AsType[*problem.Error](err); ok && p.Status == 404 {
		return f
	}
	return err
}
