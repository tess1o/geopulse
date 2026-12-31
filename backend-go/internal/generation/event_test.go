package generation

import "testing"

func TestExplanationsAsTheyAreStored(t *testing.T) {
	e := Explanation{Start: reason("ARRIVAL", param{"stopSeconds", 240}, param{"points", 3}, param{"stopSpeedKmh", 9.5}),
		Notes: []Reason{reason("CONFIRMED", param{"radiusMeters", 50}), textReason("TEST", "text", `quotes " and Київ`, "toWater", false)}, End: reason("LAST_POINT")}
	const want = `{"start":{"code":"ARRIVAL","params":{"stopSeconds":240,"points":3,"stopSpeedKmh":9.5}},"notes":[{"code":"CONFIRMED","params":{"radiusMeters":50}},` +
		`{"code":"TEST","params":{"text":"quotes \" and Київ","toWater":false}}],"end":{"code":"LAST_POINT"}}`
	if got := string(e.stored()); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := (&Explanation{}).stored(); got != nil {
		t.Errorf("nothing is stored as %s", got)
	}
}
