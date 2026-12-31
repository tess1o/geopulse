package memories

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// remembered is a memory of three years ago. The last day is not in it any more, as the end of a stay is at midnight.
func remembered(t *testing.T, k kind, id int64, name, from, to string) *candidate {
	t.Helper()
	first, end := parse(t, from), parse(t, to)
	c := newCandidate(k, id, first.start(time.UTC), end.start(time.UTC))
	c.headline, c.zone, c.first, c.last, c.qualifies, c.startsInWeek, c.yearsAgo = name, time.UTC, first, max(first, end-1), true, true, 3
	switch k {
	case namedTrip:
		c.key = fmt.Sprint("trip:", id)
	case label:
		c.key = fmt.Sprint("label:", id)
	case note:
		c.key = fmt.Sprint("note:", id)
	case rediscover:
		c.key, c.placeType, c.placeID = fmt.Sprint("rediscover-geo:", id), "geocoding", id
	}
	return c
}

func inCity(t *testing.T, k kind, id int64, city, country, from, to string) *candidate {
	t.Helper()
	c := remembered(t, k, id, city, from, to)
	c.at("", "", city, country)
	c.target, c.nights = cityKey(country, city), new(1)
	return c
}

func headlines(cards []card) (all []string) {
	for _, c := range cards {
		all = append(all, c.Headline)
	}
	return all
}

func TestHidingAPartHidesTheWholeCard(t *testing.T) {
	all := []*candidate{remembered(t, namedTrip, 1, "Japan 2022", "2022-12-14", "2022-12-24"), inCity(t, away, 2, "Tokyo", "Japan", "2022-12-14", "2022-12-18"), inCity(t, cityVisit, 3, "Kyoto", "Japan", "2022-12-16", "2022-12-17")}
	if cards, hidden := choose(all, nil, time.UTC); fmt.Sprint(headlines(cards)) != "[Japan 2022]" || hidden != 0 {
		t.Errorf("got %v, %d hidden", headlines(cards), hidden)
	}
	rule := Rule{Kind: "EVENT", SubjectKey: "city:Japan:Kyoto@2022-12-16/2022-12-17", DateFrom: new(parse(t, "2022-12-16")), DateTo: new(parse(t, "2022-12-17"))}
	if cards, hidden := choose(all, []Rule{rule}, time.UTC); len(cards) != 0 || hidden != 1 {
		t.Errorf("got %v, %d hidden", headlines(cards), hidden)
	}
}

func TestALongLabelNamesNoOtherMemories(t *testing.T) {
	abroad := remembered(t, label, 1, "Year abroad", "2022-06-01", "2023-06-01")
	abroad.qualifies = false
	cards, _ := choose([]*candidate{abroad, inCity(t, away, 2, "Lisbon", "Portugal", "2022-12-15", "2022-12-19"), remembered(t, note, 3, "First snow", "2022-12-20", "2022-12-20")}, nil, time.UTC)
	if got := fmt.Sprint(headlines(cards)); got != "[First snow Lisbon]" {
		t.Errorf("got %s", got)
	}
}

func TestWhichCardsAreChosen(t *testing.T) {
	var many []*candidate
	for i := range 7 {
		many = append(many, inCity(t, away, int64(10+i), fmt.Sprint("City ", i), "Country", fmt.Sprint("2022-12-1", i), fmt.Sprint("2022-12-1", i+1)))
	}
	if cards, _ := choose(many, nil, time.UTC); len(cards) != 5 {
		t.Errorf("got %v", headlines(cards))
	}
	cards, _ := choose([]*candidate{inCity(t, away, 10, "Lisbon", "Portugal", "2022-12-15", "2022-12-19"), inCity(t, away, 11, "Lisbon", "Portugal", "2021-12-15", "2021-12-17"),
		inCity(t, away, 12, "Porto", "Portugal", "2020-12-16", "2020-12-18"), remembered(t, rediscover, 30, "Cafe", "2020-01-01", "2020-01-02"), remembered(t, rediscover, 31, "Bakery", "2020-01-01", "2020-01-02"),
		remembered(t, note, 40, "A note", "2019-12-17", "2019-12-17")}, nil, time.UTC)
	got := headlines(cards)
	if len(got) != 4 || got[0] != "A note" || !slices.Contains(got, "Porto") || !slices.Contains(got, "Lisbon") || !strings.Contains("Cafe Bakery", got[3]) {
		t.Errorf("got %v", got)
	}
}

func TestOnlyMemoriesWithAStoryLead(t *testing.T) {
	short, long := inCity(t, cityVisit, 1, "Bucha", "Ukraine", "2022-12-16", "2022-12-17"), inCity(t, cityVisit, 2, "Irpin", "Ukraine", "2022-12-16", "2022-12-17")
	short.notRoutine, long.notRoutine = 3*3600, 4*3600
	day := inCity(t, away, 3, "Krakow", "Poland", "2022-12-16", "2022-12-17")
	day.nights = new(0)
	for _, c := range []struct {
		*candidate
		leads bool
	}{{short, false}, {long, true}, {day, false}, {inCity(t, away, 5, "Lisbon", "Portugal", "2022-12-14", "2022-12-18"), true}, {remembered(t, note, 6, "First snow", "2022-12-16", "2022-12-16"), true},
		{remembered(t, rediscover, 4, "Cafe", "2020-01-01", "2020-01-02"), false}} {
		if newCluster(c.candidate).leads() != c.leads {
			t.Errorf("%s: want %v", c.headline, c.leads)
		}
	}
}

func TestNamesOfPlaces(t *testing.T) {
	for _, c := range []struct {
		name           string
		personal       bool
		short, address string
	}{{"Café Pushka (вулиця Руська 1)", false, "Café Pushka", "вулиця Руська 1"}, {"Café (old) (main)", false, "Café (old)", "main"}, {"Mum's (new flat)", true, "Mum's (new flat)", ""}} {
		if short, address := splitName(c.name, c.personal); short != c.short || address != c.address {
			t.Errorf("%s: got %q, %q", c.name, short, address)
		}
	}
	if !isName("Café Pushka (вулиця Руська 1)", false) || isName("вулиця Руська 3", false) || !isName("Grandma's birthday", true) {
		t.Error("an address is not a name")
	}
}
