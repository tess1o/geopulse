package search

import (
	"fmt"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

func TestStartOfDays(t *testing.T) {
	for _, c := range [][3]string{
		{"UTC", "2025-03-09", "2025-03-09T00:00:00Z"},
		{"+05:30", "2025-03-09", "2025-03-08T18:30:00Z"},
		{"America/New_York", "2025-03-09", "2025-03-09T05:00:00Z"},
		{"America/New_York", "2025-03-10", "2025-03-10T04:00:00Z"},
		{"America/New_York", "2025-11-02", "2025-11-02T04:00:00Z"},
		{"America/St_Johns", "2009-11-01", "2009-11-01T02:30:00Z"},  // clocks went back at 00:01, so midnight came twice
		{"America/Sao_Paulo", "2018-11-04", "2018-11-04T03:00:00Z"}, // there was no midnight
		{"Asia/Beirut", "2024-03-31", "2024-03-30T22:00:00Z"},
		{"Pacific/Apia", "2011-12-30", "2011-12-30T10:00:00Z"}, // there was no such day
		{"Pacific/Apia", "2011-12-31", "2011-12-30T10:00:00Z"},
	} {
		if got := day(c[1]).start(zone.OrUTC(c[0])).Format(time.RFC3339); got != c[2] {
			t.Errorf("%s in %s begins at %s, want %s", c[1], c[0], got, c[2])
		}
	}
}

func TestDaysWhenClocksGoOverMidnight(t *testing.T) {
	for _, c := range []struct{ zone, from, to, want string }{
		{"UTC", "2000-01-01", "2030-01-01", "[]"},
		{"America/New_York", "2000-01-01", "2030-01-01", "[]"},
		{"America/St_Johns", "2009-06-01", "2010-01-01", "[2009-10-31 2009-11-01]"},
		{"America/St_Johns", "2009-11-01", "2009-11-02", "[2009-11-01]"},
		{"America/Sao_Paulo", "2018-06-01", "2019-06-01", "[2018-11-04 2019-02-16 2019-02-17]"},
		{"Pacific/Apia", "2011-12-01", "2012-01-15", "[2011-12-30 2011-12-31]"},
	} {
		if got := fmt.Sprint(midnightChanges(zone.OrUTC(c.zone), day(c.from), day(c.to))); got != c.want {
			t.Errorf("%+v: got %s", c, got)
		}
	}
}
