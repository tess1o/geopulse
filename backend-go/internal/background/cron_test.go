package background

import (
	"testing"
	"time"
)

func TestSchedules(t *testing.T) {
	from := time.Date(2026, 12, 29, 21, 30, 15, 500, time.UTC) // a Tuesday
	for text, want := range map[string]string{
		"0 0 3 1 * ?":       "2027-01-01T03:00:00Z",
		"0 0 3 * * ?":       "2026-12-30T03:00:00Z",
		"* * * * * ?":       "2026-12-29T21:30:16Z",
		"0 */15 * * * ?":    "2026-12-29T21:45:00Z",
		"30 30 21 * * ?":    "2026-12-29T21:30:30Z",
		"15 30 21 29 12 ?":  "2027-12-29T21:30:15Z",
		"0 0 4 ? * MON":     "2027-01-04T04:00:00Z",
		"0 0 4 ? * SAT,SUN": "2027-01-02T04:00:00Z",
		"0 5/20 8-10 * * ?": "2026-12-30T08:05:00Z",
		"0 0 0 29 FEB ?":    "2028-02-29T00:00:00Z",
	} {
		s, err := ParseSchedule(text)
		if err != nil {
			t.Errorf("%s: %v", text, err)
			continue
		}
		if got := s.Next(from).Format(time.RFC3339); got != want {
			t.Errorf("%s: got %s, want %s", text, got, want)
		}
	}
	for _, text := range []string{"", "0 3 * * *", "0 0 24 * * ?", "0 0 3 30 2 ?", "0 0 3 L * ?", "a b c d e f"} {
		if _, err := ParseSchedule(text); err == nil {
			t.Errorf("%q: no error", text)
		}
	}
	if s, err := ParseSchedule("off"); s != nil || err != nil {
		t.Errorf("off: got %v, %v", s, err)
	}
}
