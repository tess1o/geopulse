package search

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/immich"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

// These tests run in a bubble, where time only passes when everybody waits.

const me = "my-immich-user"

type span struct{ from, to string }

// fakeLibrary answers with functions, and counts.
type fakeLibrary struct {
	owner func(context.Context) (string, error)
	owned func(ctx context.Context, n int, s span) (immich.Photos, error) // n is the number of the request
	smart func(n, page int) ([]immich.Photo, bool, error)

	owners, smarts int
	spans          []span
}

func (l *fakeLibrary) Owner(ctx context.Context) (string, error) {
	l.owners++
	if l.owner != nil {
		return l.owner(ctx)
	}
	return me, nil
}

func (l *fakeLibrary) Owned(ctx context.Context, owner string, from, to time.Time) (immich.Photos, error) {
	s := span{from.Format(time.RFC3339), to.Format(time.RFC3339)}
	l.spans = append(l.spans, s)
	return l.owned(ctx, len(l.spans), s)
}

func (l *fakeLibrary) Smart(_ context.Context, _, _ string, _, _ time.Time, page, _ int) ([]immich.Photo, bool, error) {
	l.smarts++
	return l.smart(l.smarts, page)
}

func (l *fakeLibrary) connect() *connection {
	return &connection{l, connectionKey{uuid.New(), uuid.New()}}
}

func photo(id, at string) immich.Photo {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		panic(err)
	}
	return immich.Photo{ID: id, TakenAt: t}
}

func taken(photos ...immich.Photo) immich.Photos { return immich.Photos{List: photos} }

func day(text string) (d date) {
	if err := d.UnmarshalText([]byte(text)); err != nil {
		panic(err)
	}
	return d
}

// daysUntil are n days, the latest first.
func daysUntil(latest string, n int) (days []date) {
	for i := range n {
		days = append(days, day(latest).plus(-i))
	}
	return days
}

func bubble(t *testing.T, test func(t *testing.T, p *photos, zone *time.Location)) {
	t.Helper()
	newYork := zone.OrUTC("America/New_York")
	synctest.Test(t, func(t *testing.T) { test(t, newPhotos(), newYork) })
}

func (p photoPage) want(t *testing.T, text string) {
	t.Helper()
	show := func(d *date) string {
		if d == nil {
			return "-"
		}
		return d.String()
	}
	got := fmt.Sprintf("%v %s next %s retry %s limit %s", p.days, p.status, show(p.next), show(p.retry), show(p.limitDay))
	if p.incomplete {
		got += " incomplete"
	}
	if got != text {
		t.Errorf("\n got %s\nwant %s", got, text)
	}
}

func TestSmartSearchKeepsToThePeriod(t *testing.T) {
	bubble(t, func(t *testing.T, p *photos, zone *time.Location) {
		l := &fakeLibrary{smart: func(int, int) ([]immich.Photo, bool, error) {
			return []immich.Photo{photo("inside", "2025-03-10T03:59:59Z"), photo("inside", "2025-03-10T03:59:59Z"), photo("too late", "2025-03-11T04:00:00Z"),
				photo("first", "2025-03-07T05:00:00Z"), photo("too early", "2025-03-07T04:59:59Z")}, false, nil
		}}
		c := l.connect()
		for range 2 {
			days, status := p.smartDays(t.Context(), c, "mountains", day("2025-03-07"), day("2025-03-10"), zone)
			if status != photosOK || len(days) != 2 || days[day("2025-03-09")].count != 1 || days[day("2025-03-07")].shown[0].ID != "first" {
				t.Errorf("%s %v", status, days)
			}
		}
		if l.smarts != 1 {
			t.Errorf("%d requests", l.smarts)
		}
	})
}

func TestSmartSearchStopsWithEnoughPhotosOrPages(t *testing.T) {
	bubble(t, func(t *testing.T, p *photos, zone *time.Location) {
		var many []immich.Photo
		for i := range 250 {
			many = append(many, photo(fmt.Sprint(i), "2025-03-09T12:00:00Z"))
		}
		enough := &fakeLibrary{smart: func(n, page int) ([]immich.Photo, bool, error) {
			if n != page {
				t.Errorf("request %d is for page %d", n, page)
			}
			if page == 1 {
				return nil, true, nil // all of others
			}
			return many, true, nil
		}}
		days, _ := p.smartDays(t.Context(), enough.connect(), "x", day("2025-03-01"), day("2025-03-10"), zone)
		if d := days[day("2025-03-09")]; d == nil || d.count != smartSize || len(d.shown) != shownPhotos || enough.smarts != 2 {
			t.Errorf("%d requests, %+v", enough.smarts, d)
		}
		none := &fakeLibrary{smart: func(int, int) ([]immich.Photo, bool, error) { return nil, true, nil }}
		if days, status := p.smartDays(t.Context(), none.connect(), "x", day("2025-03-01"), day("2025-03-10"), zone); len(days) != 0 || status != photosOK || none.smarts != smartPages {
			t.Errorf("%d requests, %s, %v", none.smarts, status, days)
		}
	})
}

func TestSmartResultsAreRememberedForFiveMinutesAndOneConnection(t *testing.T) {
	bubble(t, func(t *testing.T, p *photos, zone *time.Location) {
		l := &fakeLibrary{smart: func(int, int) ([]immich.Photo, bool, error) { return nil, false, nil }}
		c := l.connect()
		ask := func(owners, smarts int) {
			t.Helper()
			if !p.hasSmart(t.Context(), c) {
				t.Error("the smart search works")
			}
			p.smartDays(t.Context(), c, "x", day("2025-03-01"), day("2025-03-10"), zone)
			if l.owners != owners || l.smarts != smarts {
				t.Errorf("%d and %d requests, want %d and %d", l.owners, l.smarts, owners, smarts)
			}
		}
		ask(1, 2)
		time.Sleep(299 * time.Second)
		ask(1, 2)
		time.Sleep(2 * time.Second)
		ask(2, 4)
		c.key.revision = uuid.New() // the user has changed something
		ask(3, 6)
	})
}

func TestWhyThereAreNoPhotos(t *testing.T) {
	bubble(t, func(t *testing.T, p *photos, zone *time.Location) {
		for _, c := range []struct {
			err          error
			smart, usual photoStatus
		}{
			{immich.StatusError(401), authFailed, authFailed},
			{immich.StatusError(403), authFailed, authFailed},
			{immich.StatusError(503), smartNotAvailable, unavailable},
			{errors.New("connection refused"), unavailable, unavailable},
		} {
			l := &fakeLibrary{smart: func(int, int) ([]immich.Photo, bool, error) { return nil, false, c.err },
				owned: func(context.Context, int, span) (immich.Photos, error) { return immich.Photos{}, c.err }}
			if _, status := p.smartDays(t.Context(), l.connect(), "x", day("2025-03-01"), day("2025-03-10"), zone); status != c.smart {
				t.Errorf("%v: smart %s", c.err, status)
			}
			if p.hasSmart(t.Context(), l.connect()) {
				t.Errorf("%v: the smart search does not work", c.err)
			}
			for _, with := range []bool{true, false} {
				p.filter(t.Context(), l.connect(), zone, daysUntil("2025-03-10", 3), 10, with).want(t, "[] "+string(c.usual)+" next - retry - limit -")
			}
			if photos, status := p.evidence(t.Context(), l.connect(), zone, daysUntil("2025-03-10", 3)); status != c.usual || len(photos) != 0 {
				t.Errorf("%v: evidence %s %v", c.err, status, photos)
			}
		}
	})
}

func TestDaysWithAndWithoutPhotos(t *testing.T) {
	bubble(t, func(t *testing.T, p *photos, zone *time.Location) {
		c := (&fakeLibrary{owned: func(context.Context, int, span) (immich.Photos, error) {
			return taken(photo("one", "2025-03-10T12:00:00Z"), photo("two", "2025-03-09T12:00:00Z"), photo("three", "2025-03-08T12:00:00Z")), nil
		}}).connect()
		days := daysUntil("2025-03-10", 5)
		p.filter(t.Context(), c, zone, days, 2, true).want(t, "[2025-03-10 2025-03-09] OK next 2025-03-09 retry - limit -")
		p.filter(t.Context(), c, zone, days[2:], 2, true).want(t, "[2025-03-08] OK next - retry - limit -")
		p.filter(t.Context(), c, zone, days, 1, false).want(t, "[2025-03-07] OK next 2025-03-07 retry - limit -")
		p.filter(t.Context(), c, zone, days[4:], 2, false).want(t, "[2025-03-06] OK next - retry - limit -")
		p.filter(t.Context(), c, zone, nil, 2, false).want(t, "[] OK next - retry - limit -")
	})
}

func TestAHundredDaysAreLookedAtForOnePage(t *testing.T) {
	bubble(t, func(t *testing.T, p *photos, zone *time.Location) {
		l := &fakeLibrary{owned: func(_ context.Context, _ int, s span) (immich.Photos, error) {
			if length := photo("", s.to).TakenAt.Sub(photo("", s.from).TakenAt); length > 31*24*time.Hour+time.Hour {
				t.Errorf("a request for %v", length)
			}
			return taken(), nil
		}}
		days := daysUntil("2025-04-11", 101)
		p.filter(t.Context(), l.connect(), zone, days, 10, true).want(t, "[] OK next "+days[99].String()+" retry - limit -")
		if len(l.spans) != 4 {
			t.Errorf("%d requests", len(l.spans))
		}
	})
}

func TestTooManyPhotosForOneAnswer(t *testing.T) {
	bubble(t, func(t *testing.T, p *photos, zone *time.Location) {
		l := &fakeLibrary{owned: func(_ context.Context, n int, s span) (immich.Photos, error) {
			if n == 1 {
				return immich.Photos{Truncated: true}, nil
			}
			return taken(photo("a", "2025-03-10T12:00:00Z"), photo("b", "2025-03-09T12:00:00Z")), nil
		}}
		p.filter(t.Context(), l.connect(), zone, daysUntil("2025-03-10", 2), 10, true).want(t, "[2025-03-10 2025-03-09] OK next - retry - limit -")
		if len(l.spans) != 3 {
			t.Errorf("%d requests", len(l.spans))
		}

		blocked := &fakeLibrary{owned: func(_ context.Context, _ int, s span) (immich.Photos, error) {
			return immich.Photos{List: []immich.Photo{photo("a", "2025-03-10T12:00:00Z"), photo("b", "2025-03-09T12:00:00Z")}, Truncated: s.from == "2025-03-08T05:00:00Z"}, nil
		}}
		page := p.filter(t.Context(), blocked.connect(), zone, daysUntil("2025-03-10", 3), 10, true)
		page.want(t, "[2025-03-10 2025-03-09] SOURCE_LIMIT next - retry 2025-03-09 limit 2025-03-08")
		if page.photos[day("2025-03-09")].count != 1 {
			t.Errorf("got %+v", page.photos)
		}
		for _, with := range []bool{true, false} {
			p.filter(t.Context(), blocked.connect(), zone, daysUntil("2025-03-08", 1), 10, with).want(t, "[] SOURCE_LIMIT next - retry 2025-03-09 limit 2025-03-08")
		}
	})
}

func TestASlowServer(t *testing.T) {
	bubble(t, func(t *testing.T, p *photos, zone *time.Location) {
		wait := func(ctx context.Context, d time.Duration) error {
			select {
			case <-time.After(d):
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		second := &fakeLibrary{owned: func(ctx context.Context, n int, _ span) (immich.Photos, error) {
			return taken(photo("a", "2025-03-10T12:00:00Z")), wait(ctx, 6*time.Second)
		}}
		p.filter(t.Context(), second.connect(), zone, daysUntil("2025-03-10", 32), 10, true).want(t, "[2025-03-10] OK next 2025-02-08 retry - limit - incomplete")
		first := &fakeLibrary{owned: func(ctx context.Context, _ int, _ span) (immich.Photos, error) {
			return immich.Photos{Truncated: true}, wait(ctx, 11*time.Second)
		}}
		p.filter(t.Context(), first.connect(), zone, daysUntil("2025-03-10", 32), 10, true).want(t, "[] UNAVAILABLE next - retry - limit -")
		if len(first.spans) != 1 {
			t.Errorf("%d requests", len(first.spans))
		}

		owner := &fakeLibrary{owner: func(context.Context) (string, error) { time.Sleep(time.Minute); return me, nil }}
		began := time.Now()
		p.filter(t.Context(), owner.connect(), zone, daysUntil("2025-03-10", 1), 10, true).want(t, "[] UNAVAILABLE next - retry - limit -")
		if _, status := p.evidence(t.Context(), owner.connect(), zone, daysUntil("2025-03-10", 1)); status != unavailable || time.Since(began) != 2*photoBudget {
			t.Errorf("%s after %v", status, time.Since(began))
		}
		time.Sleep(time.Minute)
	})
}

func TestEvidenceOfDaysFarFromEachOther(t *testing.T) {
	bubble(t, func(t *testing.T, p *photos, zone *time.Location) {
		running, most := 0, 0
		l := &fakeLibrary{owned: func(context.Context, int, span) (immich.Photos, error) {
			running++
			most = max(most, running)
			time.Sleep(time.Second)
			running--
			return taken(), nil
		}}
		var days []date
		for _, d := range []string{"2025-03-19", "2025-02-17", "2024-01-01", "2023-01-01", "2022-01-01", "2021-01-01"} {
			days = append(days, day(d))
		}
		photos, status := p.evidence(t.Context(), l.connect(), zone, days)
		if status != photosOK || len(photos) != 6 || most != atOnce {
			t.Errorf("%s, %d days, %d at once", status, len(photos), most)
		}
		slices.SortFunc(l.spans, func(a, b span) int { return -1 * compare(a.from, b.from) })
		if want := []span{{"2025-02-17T05:00:00Z", "2025-03-20T04:00:00Z"}, {"2024-01-01T05:00:00Z", "2024-01-02T05:00:00Z"}, {"2023-01-01T05:00:00Z", "2023-01-02T05:00:00Z"},
			{"2022-01-01T05:00:00Z", "2022-01-02T05:00:00Z"}, {"2021-01-01T05:00:00Z", "2021-01-02T05:00:00Z"}}; !slices.Equal(l.spans, want) {
			t.Errorf("got %v", l.spans)
		}
	})
}

func compare(a, b string) int {
	if a < b {
		return -1
	}
	return 1
}

func TestEvidenceWithoutTheDaysThatHaveTooManyPhotos(t *testing.T) {
	bubble(t, func(t *testing.T, p *photos, zone *time.Location) {
		l := &fakeLibrary{owned: func(_ context.Context, _ int, s span) (immich.Photos, error) {
			switch s.from {
			case "2024-02-01T05:00:00Z":
				return immich.Photos{List: []immich.Photo{photo("part", "2024-02-01T15:00:00Z")}, Truncated: true}, nil
			case "2021-01-01T05:00:00Z":
				return taken(photo("known", "2021-01-01T15:00:00Z")), nil
			}
			return taken(), nil
		}}
		photos, status := p.evidence(t.Context(), l.connect(), zone, []date{day("2025-08-01"), day("2025-07-25"), day("2024-02-01"), day("2021-01-01")})
		if status != sourceLimit || photos[day("2025-08-01")].count != 0 || photos[day("2025-07-25")].count != 0 || photos[day("2024-02-01")] != nil || photos[day("2021-01-01")].count != 1 {
			t.Errorf("%s %v", status, photos)
		}
	})
}
