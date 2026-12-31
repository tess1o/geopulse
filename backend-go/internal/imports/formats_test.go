package imports

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func parsed(t *testing.T, format Format, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	var all []string
	optional := func(v *float64) string {
		if v == nil {
			return "-"
		}
		return fmt.Sprintf("%.4g", *v)
	}
	if err := read(format, path, func(p *point) error {
		all = append(all, fmt.Sprint(p.time.Format(time.TimeOnly), " ", p.lat, ",", p.lon, " ", optional(p.velocity), " ", optional(p.accuracy), " ", optional(p.altitude)))
		return nil
	}); err != nil {
		return "error: " + err.Error()
	}
	return strings.Join(all, "; ")
}

func TestGoogle(t *testing.T) {
	for text, want := range map[string]string{
		`[{"startTime":"2024-01-01T10:00:00.000+02:00","endTime":"2024-01-01T10:12:00.000+02:00","visit":{"probability":"0.9","topCandidate":{"placeLocation":"geo:50.5,30.5"}}}]`:                  "08:00:00 50.5,30.5 0 - -; 08:05:00 50.5,30.5 0 - -; 08:10:00 50.5,30.5 0 - -; 08:12:00 50.5,30.5 0 - -",
		`[{"startTime":"2024-01-01T10:00:00Z","endTime":"2024-01-01T10:10:00Z","activity":{"start":"geo:50,30","end":"geo:51,31","distanceMeters":"6000.5","topCandidate":{"type":"in vehicle"}}}]`: "10:00:00 50,30 36 - -; 10:10:00 51,31 36 - -",
		`[{"startTime":"2024-01-01T10:00:00Z","endTime":"2024-01-01T12:00:00Z","timelinePath":[{"point":"geo:50,30","durationMinutesOffsetFromStartTime":"7"}]}]`:                                   "10:07:00 50,30 - - -",
		`{"semanticSegments":[{"startTime":"2024-01-01T10:00:00Z","endTime":"2024-01-01T10:03:00Z","visit":{"topCandidate":{"placeLocation":{"latLng":"50.1°, 30.2°"}}}},{"timelinePath":[{"point":"50.3°, 30.4°","time":"2024-01-01T11:00:00Z"}]}],"rawSignals":[{"position":{"LatLng":"1°, 2°","timestamp":"2024-01-01T12:00:00Z","speedMetersPerSecond":10,"accuracyMeters":5,"altitudeMeters":100.5}},{"wifiScan":{}}],"userLocationProfile":{}}`: "10:00:00 50.1,30.2 0 - -; 10:03:00 50.1,30.2 0 - -; 11:00:00 50.3,30.4 - - -; 12:00:00 1,2 36 5 100.5",
		`{"locations":[{"latitudeE7":501234567,"longitudeE7":301234567,"timestamp":"2024-01-01T10:00:00Z","accuracy":20,"altitude":7},{"latitudeE7":501234567,"longitudeE7":301234567,"timestampMs":"1704103260000"},{"source":"WIFI"}]}`:                                                                                                                                                                                                             "10:00:00 50.1234567,30.1234567 - 20 7; 10:01:00 50.1234567,30.1234567 - - -",
		`"text"`: "error: Unknown Google Timeline format - expected array or object",
	} {
		if got := parsed(t, google, text); got != want {
			t.Errorf("%.120s\n got %s\nwant %s", text, got, want)
		}
	}
}

func TestGeoJSONAndGPX(t *testing.T) {
	for text, want := range map[string]string{
		`{"type":"FeatureCollection","features":[{"geometry":{"type":"Point","coordinates":[30,50,7]},"properties":{"time":"2024-01-01T10:00:00Z","speed":"5","accuracy":3}},{"geometry":null},{"geometry":{"type":"Point","coordinates":[30,95]},"properties":{"timestamp":"2024-01-01T10:00:00Z"}}]}`: "10:00:00 50,30 5 3 7",
		`{"features":[{"geometry":{"type":"LineString","coordinates":[[30,50],[31,51],[32,52]]},"properties":{"timestamp":[1704103200,"1704103260000"],"altitude":[1,null,3]}}],"type":"FeatureCollection"}`:                                                                                            "10:00:00 50,30 - - 1; 10:01:00 51,31 - - -",
		`{"type":"Feature"}`: "error: GeoJSON type must be 'FeatureCollection', found: Feature",
		`{"a":[1,{"b":2}]}`:  "error: GeoJSON FeatureCollection must have 'features' array",
	} {
		if got := parsed(t, geoJSON, text); got != want {
			t.Errorf("%.120s\n got %s\nwant %s", text, got, want)
		}
	}
	const file = `<?xml version="1.0"?><gpx xmlns="http://www.topografix.com/GPX/1/1"><wpt lat="1" lon="2"><time>2024-01-01T09:00:00Z</time><name>A</name></wpt><trk><trkseg>
		<trkpt lat="50" lon="30"><ele>100</ele><time>2024-01-01T10:00:00Z</time><speed>10</speed></trkpt><trkpt lat="50" lon="30"/></trkseg></trk></gpx>`
	if got, want := parsed(t, gpx, file), "09:00:00 1,2 0 - -; 10:00:00 50,30 36 - 100"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
