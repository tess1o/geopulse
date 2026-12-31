package memories

import (
	"testing"
	"time"
)

func parse(t *testing.T, text string) (d day) {
	t.Helper()
	if err := d.UnmarshalText([]byte(text)); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestEditions(t *testing.T) {
	day := func(text string) day { return parse(t, text) }
	for today, want := range map[string]string{"2026-12-13": "2026-12-13", "2026-12-19": "2026-12-13", "2026-12-20": "2026-12-20", "2027-01-01": "2026-12-27"} {
		if got := editionOf(day(today)).first().String(); got != want {
			t.Errorf("%s: got %s, want %s", today, got, want)
		}
	}
	for _, c := range []struct {
		edition, then string
		years         int // or 0 when it is not in the week
	}{
		{"2026-12-13", "2023-12-13", 3}, {"2026-12-13", "2023-12-19", 3}, {"2026-12-13", "2023-12-20", 0}, {"2026-12-13", "2023-12-12", 0}, {"2026-12-13", "2026-12-14", 0},
		{"2026-12-27", "2024-12-31", 2}, {"2026-12-27", "2024-01-02", 3}, // the week is in two years
		{"2026-02-22", "2024-02-29", 2}, {"2026-03-01", "2024-02-29", 0}, {"2028-02-27", "2024-02-29", 4},
	} {
		years, ok := editionOf(day(c.edition)).yearsSince(day(c.then))
		if ok != (c.years > 0) || ok && years != c.years {
			t.Errorf("%+v: got %d, %v", c, years, ok)
		}
	}
	if years, begins, ok := editionOf(day("2026-12-27")).overlap(day("2024-12-20"), day("2025-01-02")); years != 2 || begins || !ok {
		t.Errorf("got %d, %v, %v", years, begins, ok)
	}
	if a, b := editionOf(day("1970-01-04")).number(), editionOf(day("1970-01-18")).number(); a != 0 || b != 2 {
		t.Errorf("got %d and %d", a, b)
	}
	windows := editionOf(day("2026-12-13")).windows(day("2024-12-01"))
	if len(windows) != 2 || windows[0].to.Sub(windows[0].from) != 9*24*time.Hour+52*time.Hour {
		t.Errorf("got %v", windows)
	}
}

func TestNames(t *testing.T) {
	for _, c := range []struct {
		name           string
		personal       bool
		short, address string
	}{{"Museum (Rynok 1, Lviv)", false, "Museum", "Rynok 1, Lviv"}, {"Museum (Rynok 1)", true, "Museum (Rynok 1)", ""}, {"Rynok 1", false, "Rynok 1", ""}} {
		if short, address := splitName(c.name, c.personal); short != c.short || address != c.address {
			t.Errorf("%+v: got %q, %q", c, short, address)
		}
	}
	if got := cityKey("Côte d'Ivoire", "A~b* c"); got != "city:C%C3%B4te+d%27Ivoire:A%7Eb*+c" { // as in Java, which has saved such keys
		t.Errorf("got %s", got)
	}
}
