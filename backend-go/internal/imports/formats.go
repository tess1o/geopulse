package imports

import (
	"archive/zip"
	"bufio"
	"bytes"
	stdcsv "encoding/csv"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/gpssource"
	"github.com/tess1o/geopulse/backend-go/internal/lenient"
)

// point is a position from a file.
type point struct {
	time      time.Time
	lat, lon  float64
	accuracy  *float64
	altitude  *float64
	velocity  *float64 // km/h
	battery   *float64
	device    string
	source    string
	telemetry *string    // JSON
	arrived   *time.Time // at the server that had the point before; nil for now
}

func (p *point) valid() bool {
	return !p.time.IsZero() && math.Abs(p.lat) <= 90 && math.Abs(p.lon) <= 180 // false for NaN
}

// telemetry is what a tracker sent besides the position, if PostgreSQL can save it: it has no text with the character zero.
func telemetry(object jsontext.Value) *string {
	if object.Kind() != '{' || string(object) == "{}" || !object.IsValid() || bytes.Contains(object, []byte(`\u0000`)) {
		return nil
	}
	return new(string(object))
}

type each func(*point) error

// read gives all points of a file to a function. Points without a time or place are left out.
func read(format Format, path string, each each) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	valid := func(p *point) error {
		if !p.valid() {
			return nil
		}
		return each(p)
	}
	in := bufio.NewReaderSize(file, 256<<10)
	if mark, _ := in.Peek(3); string(mark) == "\ufeff" {
		_, _ = in.Discard(3)
	}
	switch format {
	case csv:
		return readCSV(in, valid)
	case geoJSON:
		return readGeoJSON(in, valid)
	case ownTracks:
		return readOwnTracks(in, valid)
	case google:
		return readGoogle(in, valid)
	case gpx:
		return readGPX(in, valid)
	case gpxZip:
		return readGPXFiles(path, valid)
	}
	return fmt.Errorf("no reader for %s", format)
}

func readCSV(in io.Reader, each each) error {
	r := stdcsv.NewReader(in)
	r.FieldsPerRecord, r.LazyQuotes, r.ReuseRecord = -1, true, true
	header, err := r.Read()
	if errors.Is(err, io.EOF) {
		return errors.New("CSV file is empty")
	}
	if err != nil || len(header) < 3 || header[0] != "timestamp" || header[1] != "latitude" || header[2] != "longitude" {
		return errors.New("Invalid CSV header. Expected: timestamp,latitude,longitude,accuracy,velocity,altitude,battery,device_id,source_type")
	}
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil || len(row) < 3 {
			continue // one bad line is no reason to refuse the rest
		}
		column := func(i int) string {
			if i >= len(row) {
				return ""
			}
			return strings.TrimSpace(row[i])
		}
		p, bad := point{source: "CSV", device: column(7)}, false
		number := func(i int) *float64 {
			if column(i) == "" {
				return nil
			}
			v, err := strconv.ParseFloat(column(i), 64)
			bad = bad || err != nil
			return &v
		}
		lat, lon := number(1), number(2)
		p.accuracy, p.velocity, p.altitude, p.battery = number(3), number(4), number(5), number(6)
		if p.time, err = time.Parse(time.RFC3339, column(0)); err != nil || bad || lat == nil || lon == nil {
			continue
		}
		p.lat, p.lon = *lat, *lon
		if name := strings.ToUpper(column(8)); gpssource.IsType(name) {
			p.source = name
		}
		p.telemetry = telemetry(jsontext.Value(column(9)))
		if err := each(&p); err != nil {
			return err
		}
	}
}

// field goes to the value of one field of the object that begins here, and skips the others before it.
func field(d *jsontext.Decoder, use func(name string) (bool, error)) error {
	if token, err := d.ReadToken(); err != nil || token.Kind() != '{' {
		return errors.Join(err, errors.New("the file must begin with an object"))
	}
	for d.PeekKind() != '}' {
		name, err := d.ReadToken()
		if err != nil {
			return err
		}
		used, err := use(name.String())
		if err == nil && !used {
			err = d.SkipValue()
		}
		if err != nil {
			return err
		}
	}
	_, err := d.ReadToken()
	return err
}

// list decodes the values of an array one after the other.
func list[T any](d *jsontext.Decoder, what string, each func(*T) error) error {
	token, err := d.ReadToken()
	if err != nil {
		return err
	}
	if token.Kind() != '[' {
		return fmt.Errorf("%s must be an array", what)
	}
	for d.PeekKind() != ']' {
		var v T
		if err := json.UnmarshalDecode(d, &v, lenient.Values); err != nil {
			return err
		}
		if err := each(&v); err != nil {
			return err
		}
	}
	_, err = d.ReadToken()
	return err
}

// largestValue is for files where a single value may have a whole journey.
const largestValue = 256 << 20

func newDecoder(in io.Reader) *jsontext.Decoder { return boundedDecoder(in, largestValue) }

// boundedDecoder refuses a value with more bytes than that, because all of a value is in memory at once.
func boundedDecoder(in io.Reader, most int64) *jsontext.Decoder {
	b := &bounded{in: in, most: most}
	b.d = jsontext.NewDecoder(b, jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	return b.d
}

type bounded struct {
	in         io.Reader
	d          *jsontext.Decoder
	read, most int64
}

func (b *bounded) Read(p []byte) (int, error) {
	if b.read-b.d.InputOffset() > b.most {
		return 0, fmt.Errorf("a single value has more than %d MB", b.most>>20)
	}
	n, err := b.in.Read(p)
	b.read += int64(n)
	return n, err
}

type message struct {
	Lat      *float64       `json:"lat"`
	Lon      *float64       `json:"lon"`
	Time     *int64         `json:"tst"`
	Accuracy *float64       `json:"acc"`
	Altitude *float64       `json:"alt"`
	Battery  *float64       `json:"batt"`
	Velocity *float64       `json:"vel"`
	Device   *string        `json:"tid"`
	More     jsontext.Value `json:"ext"`
}

func (m *message) point(device string) (p point, ok bool) {
	if m.Lat == nil || m.Lon == nil || m.Time == nil {
		return p, false
	}
	p = point{time: time.Unix(*m.Time, 0).UTC(), lat: *m.Lat, lon: *m.Lon, accuracy: m.Accuracy, altitude: m.Altitude, velocity: m.Velocity, battery: m.Battery, device: device, source: "OWNTRACKS"}
	if m.Device != nil {
		p.device = *m.Device
	}
	p.telemetry = telemetry(m.More)
	return p, true
}

func readOwnTracks(in io.Reader, each each) error {
	d := newDecoder(in)
	take := func(m *message) error {
		if p, ok := m.point("owntracks-import"); ok {
			return each(&p)
		}
		return nil
	}
	if d.PeekKind() == '[' {
		return list(d, "The file", take)
	}
	found := false
	err := field(d, func(name string) (bool, error) {
		if name != "locations" {
			return false, nil
		}
		found = true
		return true, list(d, "OwnTracks JSON object field 'locations'", take)
	})
	if err == nil && !found {
		err = errors.New("OwnTracks JSON object must contain a locations array")
	}
	return err
}

type feature struct {
	Geometry *struct {
		Type        string         `json:"type"`
		Coordinates jsontext.Value `json:"coordinates"`
	} `json:"geometry"`
	Properties map[string]any `json:"properties"`
}

func readGeoJSON(in io.Reader, each each) error {
	d := newDecoder(in)
	found := false
	err := field(d, func(name string) (bool, error) {
		switch name {
		case "type":
			token, err := d.ReadToken()
			if err == nil && token.String() != "FeatureCollection" {
				err = fmt.Errorf("GeoJSON type must be 'FeatureCollection', found: %s", token.String())
			}
			return true, err
		case "features":
			found = true
			return true, list(d, "'features'", func(f *feature) error { return f.points(each) })
		}
		return false, nil
	})
	if err == nil && !found {
		err = errors.New("GeoJSON FeatureCollection must have 'features' array")
	}
	return err
}

func (f *feature) points(each each) error {
	if f.Geometry == nil {
		return nil
	}
	var positions [][]*float64
	single := f.Geometry.Type == "Point"
	switch f.Geometry.Type {
	case "Point":
		var one []*float64
		if json.Unmarshal(f.Geometry.Coordinates, &one) != nil {
			return nil
		}
		positions = [][]*float64{one}
	case "MultiPoint", "LineString":
		if json.Unmarshal(f.Geometry.Coordinates, &positions) != nil {
			return nil
		}
	}
	for i, c := range positions {
		if len(c) < 2 || c[0] == nil || c[1] == nil {
			continue
		}
		index := i
		if single {
			index = -1
		}
		p := point{time: parseTime(f.value(index, "timestamp", "time")), lat: *c[1], lon: *c[0], altitude: number(f.value(index, "altitude")),
			velocity: number(f.value(index, "velocity", "speed")), accuracy: number(f.value(index, "accuracy")), battery: number(f.value(index, "battery")), device: "geojson-import", source: "GEOJSON"}
		if len(c) > 2 && c[2] != nil {
			p.altitude = c[2]
		}
		if p.battery != nil {
			p.battery = new(math.Trunc(*p.battery))
		}
		if device := f.value(index, "deviceId", "device_id"); device != nil {
			p.device = fmt.Sprint(device)
		}
		if err := each(&p); err != nil {
			return err
		}
	}
	return nil
}

// value returns a property by any of its names. When it is a list, it has one value for each position.
func (f *feature) value(index int, names ...string) any {
	for _, name := range names {
		switch v := f.Properties[name].(type) {
		case nil:
			continue
		case []any:
			if index < 0 {
				index = 0
			}
			if index >= len(v) {
				return nil
			}
			return v[index]
		default:
			return v
		}
	}
	return nil
}

func number(v any) *float64 {
	switch v := v.(type) {
	case float64:
		return &v
	case string:
		if n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return &n
		}
	}
	return nil
}

// parseTime reads a time as text or as seconds or milliseconds since 1970.
func parseTime(v any) time.Time {
	text := ""
	switch v := v.(type) {
	case string:
		text = strings.TrimSpace(v)
	case float64:
		text = strconv.FormatFloat(v, 'f', -1, 64)
	}
	if t, err := time.Parse(time.RFC3339, text); err == nil {
		return t.UTC()
	}
	n, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return time.Time{}
	}
	if n > 1e12 {
		n /= 1000
	}
	return time.UnixMicro(int64(math.Round(n * 1e6))).UTC()
}

func readGPX(in io.Reader, each each) error {
	type gpxPoint struct {
		Lat   string `xml:"lat,attr"`
		Lon   string `xml:"lon,attr"`
		Time  string `xml:"time"`
		Ele   string `xml:"ele"`
		Speed string `xml:"speed"`
		// Garmin and others have it in an extension
		Extension string `xml:"extensions>speed"`
	}
	d := xml.NewDecoder(in)
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	d.Strict = true
	for {
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("Failed to parse GPX XML: %w", err)
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "trkpt" && start.Name.Local != "wpt" {
			continue
		}
		var g gpxPoint
		if err := d.DecodeElement(&g, &start); err != nil {
			return fmt.Errorf("Failed to parse GPX XML: %w", err)
		}
		lat, lon := number(g.Lat), number(g.Lon)
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(g.Time))
		if err != nil || lat == nil || lon == nil {
			continue
		}
		p := point{time: t.UTC(), lat: *lat, lon: *lon, altitude: number(g.Ele), device: "gpx-import", source: "GPX"}
		if start.Name.Local == "wpt" {
			p.device, p.velocity = "gpx-waypoint-import", new(0.0)
		} else if speed := number(g.Speed); speed != nil {
			p.velocity = new(*speed * 3.6)
		} else if speed := number(g.Extension); speed != nil {
			p.velocity = new(*speed * 3.6)
		}
		if err := each(&p); err != nil {
			return err
		}
	}
}

// saveError is a fault while saving, not of the file.
type saveError struct{ error }

func (e saveError) Unwrap() error { return e.error }

func readGPXFiles(path string, each each) error {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("File is not a valid ZIP archive: %w", err)
	}
	defer archive.Close()
	files := 0
	for _, f := range archive.File {
		if f.FileInfo().IsDir() || !strings.HasSuffix(strings.ToLower(f.Name), ".gpx") {
			continue
		}
		files++
		in, err := f.Open()
		if err != nil {
			continue
		}
		err = readGPX(in, each)
		in.Close()
		if _, ok := errors.AsType[saveError](err); ok {
			return err
		} // a broken file does not keep the others out
	}
	if files == 0 {
		return errors.New("ZIP file contains no valid GPX files")
	}
	return nil
}
