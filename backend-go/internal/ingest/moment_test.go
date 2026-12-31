package ingest

import (
	"encoding/json/jsontext"
	"testing"
	"time"
)

func TestMoments(t *testing.T) {
	for text, want := range map[string]string{ // "" when it is no time
		`"2026-03-09T12:34:56Z"`: "2026-03-09T12:34:56Z", `"2026-03-09T14:34:56+02:00"`: "2026-03-09T12:34:56Z", `"2026-03-09T14:34:56+0200"`: "2026-03-09T12:34:56Z",
		`"2026-03-09 12:34:56"`: "2026-03-09T12:34:56Z", `"2026-03-09T13:59:50.005+00:00"`: "2026-03-09T13:59:50.005Z", ` "2026-03-09T12:34" `: "2026-03-09T12:34:00Z",
		`1700000000`: "2023-11-14T22:13:20Z", `1700000000000`: "2023-11-14T22:13:20Z", `"1700000000"`: "2023-11-14T22:13:20Z", `1700000000.25`: "2023-11-14T22:13:20.25Z",
		`"not-a-date"`: "", `null`: "", `true`: "", `""`: "", `{}`: "", `"2026-03-09"`: "", `1e30`: "",
	} {
		got := ""
		if at, ok := parseMoment(jsontext.Value(text)); ok {
			got = at.Format(time.RFC3339Nano)
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", text, got, want)
		}
	}
	if _, ok := parseMoment(nil); ok {
		t.Error("a missing value is no time")
	}
}
