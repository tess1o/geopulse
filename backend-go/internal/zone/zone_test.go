package zone

import (
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	summer := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	for name, want := range map[string]string{"Europe/Kyiv": "15:00", "+02:00": "14:00", "-3": "09:00", "UTC+5": "17:00", "GMT-0530": "06:30", "Z": "12:00", "UTC": "12:00"} {
		location, err := Load(name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if got := summer.In(location).Format("15:04"); got != want {
			t.Errorf("%s: got %s, want %s", name, got, want)
		}
	}
	for _, name := range []string{"", "Local", "Nowhere", "+19", "+2:77", "../etc/passwd"} {
		if location, err := Load(name); err == nil {
			t.Errorf("%q: got %v", name, location)
		}
	}
}

func TestForPostgres(t *testing.T) {
	for name, want := range map[string]string{"Asia/Kolkata": "Asia/Kolkata", "+05:30": "UTC-05:30", "UTC-3": "UTC+03:00", "Z": "UTC", "UTC": "UTC", "+0": "UTC-00:00", "nowhere": "UTC"} {
		if got := ForPostgres(OrUTC(name)); got != want {
			t.Errorf("%s: got %s, want %s", name, got, want)
		}
	}
}
