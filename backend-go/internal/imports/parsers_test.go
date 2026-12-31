package imports

import (
	"fmt"
	"strings"
	"testing"
)

func TestGeoJSONGeometries(t *testing.T) {
	collection := func(features ...string) string {
		return `{"type": "FeatureCollection", "features": [` + strings.Join(features, ",") + `]}`
	}
	feature := func(kind, coordinates, properties string) string {
		return fmt.Sprintf(`{"type": "Feature", "geometry": {"type": %q, "coordinates": %s}, "properties": {%s}}`, kind, coordinates, properties)
	}
	const noon = `"timestamp": "2024-01-01T12:00:00Z"`
	for name, c := range map[string][2]string{
		"points":     {collection(feature("Point", "[-122.4194, 37.7749]", noon), feature("Point", "[-122.4195, 37.775]", `"timestamp": "2024-01-01T12:05:00Z"`)), "12:00:00 37.7749,-122.4194 - - -; 12:05:00 37.775,-122.4195 - - -"},
		"MultiPoint": {collection(feature("MultiPoint", "[[1, 2], [3, 4, 15.5], [5, 6]]", noon)), "12:00:00 2,1 - - -; 12:00:00 4,3 - - 15.5; 12:00:00 6,5 - - -"},
		"values of each point": {collection(feature("MultiPoint", "[[1, 2], [3, 4], [5, 6]]", `"accuracy": [48, 62.5, 65], "altitude": [763, null, 812], "speed": [0, null, 12.5], "bearing": [0, 180, 270], "battery": [50, 50, 49],
			"time": ["2026-07-05T11:30:31.000Z", "2026-07-05T11:36:07.000Z", "2026-07-05T11:42:59.000Z"]`)), "11:30:31 2,1 0 48 763; 11:36:07 4,3 - 62.5 -; 11:42:59 6,5 12.5 65 812"},
		"some wrong":          {collection(feature("MultiPoint", "[[1, 2], [-181, 3], [], [5, 6, 15.5]]", noon)), "12:00:00 2,1 - - -; 12:00:00 6,5 - - 15.5"},
		"a point without any": {collection(feature("Point", "[]", noon), feature("Point", "[1, 2]", noon)), "12:00:00 2,1 - - -"},
		"nothing":             {collection(), ""},
		"no list of features": {`{"type": "FeatureCollection"}`, "error: GeoJSON FeatureCollection must have 'features' array"},
	} {
		if got := parsed(t, geoJSON, c[0]); got != c[1] {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c[1])
		}
	}
	if got := parsed(t, geoJSON, `{"type": "FeatureCollection", "features": [{"type": "Feature"`); !strings.HasPrefix(got, "error: ") {
		t.Errorf("a file that was cut off: %s", got)
	}
	many := make([]string, 10_000)
	for i := range many {
		many[i] = feature("Point", fmt.Sprintf("[%f, %f]", float64(i)/1e4, float64(i)/1e4), noon)
	}
	if n := strings.Count(parsed(t, geoJSON, collection(many...)), ";") + 1; n != len(many) {
		t.Errorf("%d points", n)
	}
}

// A broken point does not take the next one with it, whatever is inside.
func TestGPXWithBrokenPoints(t *testing.T) {
	const inside = `<extensions><nested><value>x</value></nested></extensions><time>2026-01-01T00:00:00Z</time>`
	const file = `<gpx version="1.1" creator="x"><wpt lat="51.5073"><name>No longitude</name>` + inside + `</wpt><wpt lat="51.508" lon="-0.123"><name>Good</name><ele>101</ele><time>2026-01-01T00:01:00Z</time></wpt>
		<trk><trkseg><trkpt lat="not-a-number" lon="-0.1235"><ele>100</ele>` + inside + `</trkpt><trkpt lat="51.509" lon="-0.124"><ele>102</ele><time>2026-01-01T00:02:00Z</time></trkpt></trkseg></trk></gpx>`
	if got, want := parsed(t, gpx, file), "00:01:00 51.508,-0.123 0 - 101; 00:02:00 51.509,-0.124 - - 102"; got != want {
		t.Errorf(" got %s\nwant %s", got, want)
	}
}

// Old exports are a list, those of the recorder's tool ocat have it inside of an object.
func TestOwnTracksFiles(t *testing.T) {
	const one, two = `{"_type": "location", "lat": 50.5, "lon": 30.5, "tst": 1704103200, "acc": 5, "vel": 36, "tid": "ab"}`, `{"_type": "location", "lat": 51, "lon": 31, "tst": 1704103260}`
	const want = "10:00:00 50.5,30.5 36 5 -; 10:01:00 51,31 - - -"
	for name, c := range map[string][2]string{
		"a list":            {`[` + one + `, ` + two + `]`, want},
		"an object":         {`{"locations": [` + one + `, ` + two + `]}`, want},
		"with other values": {`{"count": 2, "meta": {"a": [1, 2]}, "locations": [` + one + `, ` + two + `], "status": 200}`, want},
		"other messages":    {`[{"_type": "lwt", "tst": 1}, ` + two + `]`, "10:01:00 51,31 - - -"},
	} {
		if got := parsed(t, ownTracks, c[0]); got != c[1] {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c[1])
		}
	}
	for _, wrong := range []string{`{"count": 0}`, `{"locations": {"a": 1}}`, `{"locations": "x"}`, `"x"`} {
		if got := parsed(t, ownTracks, wrong); !strings.HasPrefix(got, "error: ") {
			t.Errorf("%s: %s", wrong, got)
		}
	}
}
