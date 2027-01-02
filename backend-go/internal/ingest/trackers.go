package ingest

import (
	"cmp"
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What the other trackers send. Points without a usable position stay in the list as invalid ones, so that users see that
// something is wrong.

// overland is also what Dawarich takes: GeoJSON features.
//
//openapi:schema OverlandLocations
type overland struct {
	Locations []*overlandLocation `json:"locations"`
}

//openapi:schema OverlandLocationMessage
type overlandLocation struct {
	Type       *string             `json:"type"`
	Geometry   *overlandGeometry   `json:"geometry"`
	Properties *overlandProperties `json:"properties"`
}

func (l *overlandLocation) point() Point {
	if l == nil || l.Properties == nil || l.Properties.Timestamp == nil || l.Geometry == nil || len(l.Geometry.Coordinates) < 2 {
		return Point{Invalid: true}
	}
	at := l.Geometry.Coordinates
	p := Point{Device: l.Properties.DeviceID, Time: l.Properties.Timestamp.Time, Accuracy: l.Properties.Accuracy}
	p.place(&at[1], &at[0])
	return p
}

func (o *overland) points() (points []Point) {
	for _, l := range o.Locations {
		p := l.point()
		if p.Invalid || l.Type == nil {
			points = append(points, Point{Invalid: true})
			continue
		}
		// What Overland leaves out counts as 0.
		p.Battery = new(l.Properties.BatteryLevel * 100)
		p.Speed = times(cmp.Or(l.Properties.Speed, new(0.0)), metersPerSecond)
		p.Altitude = cmp.Or(l.Properties.Altitude, new(0.0))
		points = append(points, p)
	}
	return points
}

func (o *overland) dawarichPoints() (points []Point) {
	for _, l := range o.Locations {
		p := l.point()
		if !p.Invalid {
			p.Battery, p.Altitude = new(-1.0), rounded(l.Properties.Altitude)
			if p.Speed = times(l.Properties.Speed, metersPerSecond); p.Speed != nil {
				*p.Speed = max(*p.Speed, 0) // below 0 means that it is not known
			}
		}
		points = append(points, p)
	}
	return points
}

//openapi:schema HomeAssistantGpsData
type homeAssistant struct {
	DeviceID  string      `json:"device_id"`
	Timestamp *moment     `json:"timestamp"`
	Location  *haLocation `json:"location"`
	Battery   *haBattery  `json:"battery"`
}

func (h *homeAssistant) point() Point {
	if h == nil || h.Location == nil {
		return Point{Invalid: true}
	}
	p := Point{Device: h.DeviceID, Time: time.Now(), Accuracy: h.Location.Accuracy, Speed: times(h.Location.Speed, metersPerSecond), Altitude: rounded(h.Location.Altitude)}
	if h.Timestamp != nil {
		p.Time = h.Timestamp.Time
	}
	if h.Battery != nil && h.Battery.Level != nil {
		p.Battery = new(float64(*h.Battery.Level))
	}
	p.place(h.Location.Latitude, h.Location.Longitude)
	return p
}

// batch returns the points of a queue, the oldest first. Without a time they are of no use there.
func batch(queue []*homeAssistant) (points []Point) {
	for _, h := range queue {
		p := Point{Invalid: true}
		if h != nil && h.Timestamp != nil {
			p = h.point()
			p.Time = h.Timestamp.Time
		}
		points = append(points, p)
	}
	slices.SortStableFunc(points, func(a, b Point) int { return a.Time.Compare(b.Time) })
	return points
}

type colota struct {
	Lat  *float64 `json:"lat"`
	Lon  *float64 `json:"lon"`
	Acc  *float64 `json:"acc"`
	Tst  *int64   `json:"tst"`
	Alt  *float64 `json:"alt"`
	Vel  *float64 `json:"vel"` // m/s
	Batt *float64 `json:"batt"`
}

func (c *colota) point() (Point, error) {
	l := location{Lat: c.Lat, Lon: c.Lon, Tst: c.Tst, Acc: c.Acc, Batt: c.Batt, Vel: c.Vel, Alt: c.Alt}
	return l.point("Colota", metersPerSecond)
}

//openapi:schema TraccarPositionData
type traccar struct {
	Position *traccarPosition `json:"position"`
	Device   *traccarDevice   `json:"device"`
}

func (t *traccar) point() Point {
	pos := t.Position
	if pos == nil {
		return Point{Invalid: true}
	}
	p := Point{Device: t.device(), Accuracy: pos.Accuracy, Battery: t.battery(), Speed: times(pos.Speed, knots), Altitude: pos.Altitude}
	p.place(pos.Latitude, pos.Longitude)
	for _, value := range []jsontext.Value{pos.FixTime, pos.DeviceTime, pos.ServerTime} {
		if at, ok := parseMoment(value); ok {
			p.Time = at
			return p
		}
	}
	return Point{Invalid: true}
}

func (t *traccar) device() string {
	if d := t.Device; d != nil {
		switch {
		case strings.TrimSpace(d.UniqueID) != "":
			return d.UniqueID
		case strings.TrimSpace(d.Name) != "":
			return d.Name
		case d.ID != nil:
			return "traccar-" + strconv.FormatInt(*d.ID, 10)
		}
	}
	if t.Position.DeviceID != nil {
		return "traccar-" + strconv.FormatInt(*t.Position.DeviceID, 10)
	}
	return "Traccar"
}

// battery returns the charge. Some devices only send "battery", which others use for the voltage.
func (t *traccar) battery() *float64 {
	number := func(name string) *float64 {
		v, err := strconv.ParseFloat(strings.Trim(string(t.Position.Attributes[name]), `"`), 64)
		if err != nil {
			return nil
		}
		return &v
	}
	if level := number("batteryLevel"); level != nil {
		return level
	}
	if level := number("battery"); level != nil && *level >= 0 && *level <= 100 {
		return level
	}
	return nil
}

// routes returns the sources a position is for: those for its device, else those for any.
func (t *traccar) routes(sources []Source) []Source {
	normalize := func(id string) string { return strings.ToLower(strings.TrimSpace(id)) }
	of := func(device string) []Source {
		return slices.DeleteFunc(slices.Clone(sources), func(s Source) bool { return normalize(*cmp.Or(s.DeviceID, new(""))) != device })
	}
	if t.Device != nil && normalize(t.Device.UniqueID) != "" {
		if exact := of(normalize(t.Device.UniqueID)); len(exact) > 0 {
			return exact
		}
	}
	return of("")
}

// appPoints is what the mobile app sends.
//
//openapi:schema GpsPointsRetentionRequest
type appPoints struct {
	Points []*appPoint `json:"points" openapi:"items=GpsPointDTO"`
}

type appPoint struct {
	Timestamp   *moment         `json:"timestamp"`
	Coordinates *appCoordinates `json:"coordinates"`
	Accuracy    *float64        `json:"accuracy"`
	Battery     *float64        `json:"battery"`
	Velocity    *float64        `json:"velocity"` // m/s
	Altitude    *float64        `json:"altitude"`
}

type appCoordinates struct {
	Lat *float64 `json:"lat"`
	Lng *float64 `json:"lng"`
}

func (a *appPoints) points(device string) (points []Point) {
	for _, q := range a.Points {
		p := Point{Invalid: true}
		if q != nil && q.Timestamp != nil && q.Coordinates != nil {
			p = Point{Device: device, Time: q.Timestamp.Time, Accuracy: q.Accuracy, Battery: q.Battery, Speed: times(q.Velocity, metersPerSecond), Altitude: q.Altitude}
			p.place(cmp.Or(q.Coordinates.Lat, new(0.0)), cmp.Or(q.Coordinates.Lng, new(0.0)))
		}
		points = append(points, p)
	}
	slices.SortStableFunc(points, func(a, b Point) int { return a.Time.Compare(b.Time) })
	return points
}

type overlandGeometry struct {
	Coordinates []float64 `json:"coordinates"` // longitude, latitude
}

type overlandProperties struct {
	Timestamp    *moment  `json:"timestamp"`
	DeviceID     string   `json:"device_id"`
	Accuracy     *float64 `json:"horizontal_accuracy"`
	BatteryLevel float64  `json:"battery_level"` // 0 to 1
	Speed        *float64 `json:"speed"`         // m/s
	Altitude     *float64 `json:"altitude"`
}

//openapi:schema HomeAssistantLocation
type haLocation struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
	Accuracy  *float64 `json:"accuracy"`
	Altitude  *float64 `json:"altitude"`
	Speed     *float64 `json:"speed"` // m/s
}

//openapi:schema HomeAssistantBattery
type haBattery struct {
	Level *int `json:"level"`
}

type traccarPosition struct {
	DeviceID  *int64   `json:"deviceId"`
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
	Altitude  *float64 `json:"altitude"`
	Speed     *float64 `json:"speed"` // knots
	Accuracy  *float64 `json:"accuracy"`
	// Date-time as ISO-8601 text or epoch seconds or milliseconds.
	FixTime jsontext.Value `json:"fixTime" example:"\"2025-06-07T09:15:30.000+00:00\""`
	// Date-time as ISO-8601 text or epoch seconds or milliseconds.
	DeviceTime jsontext.Value `json:"deviceTime" example:"\"2025-06-07T09:15:30.000+00:00\""`
	// Date-time as ISO-8601 text or epoch seconds or milliseconds.
	ServerTime jsontext.Value            `json:"serverTime" example:"\"2025-06-07T09:15:30.000+00:00\""`
	Attributes map[string]jsontext.Value `json:"attributes"`
}

type traccarDevice struct {
	ID       *int64 `json:"id"`
	Name     string `json:"name"`
	UniqueID string `json:"uniqueId"`
}

type dawarich overland
