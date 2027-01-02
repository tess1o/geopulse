package digest

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

//
//openapi:schema Milestone
type Milestone struct {
	ID          string          `json:"id"`
	Title       problem.Message `json:"title"`
	Description problem.Message `json:"description"`
	Icon        string          `json:"icon"`
	Tier        string          `json:"tier"`
	Category    string          `json:"category"`
}

// tiers begin with the highest, as the thresholds do.
var tiers = [4]struct{ name, icon string }{{"diamond", "💎"}, {"gold", "🥇"}, {"silver", "🥈"}, {"bronze", "🥉"}}

type threshold struct {
	least float64
	id    string
	title string
	text  string // with # for the value
}

type category struct {
	name            string
	monthly, yearly [4]threshold
}

var categories = []category{
	{"distance", [4]threshold{
		{2000, "distance_champion", "Distance Champion", "Traveled # km this month"},
		{1000, "road_warrior", "Road Warrior", "Traveled # km this month"},
		{500, "active_explorer", "Active Explorer", "Traveled # km this month"},
		{100, "local_traveler", "Local Traveler", "Traveled # km this month"},
	}, [4]threshold{
		{25000, "epic_traveler", "Epic Traveler", "Traveled # km this year"},
		{10000, "road_warrior", "Road Warrior", "Traveled # km this year"},
		{5000, "active_explorer", "Active Explorer", "Traveled # km this year"},
		{1000, "casual_traveler", "Casual Traveler", "Traveled # km this year"},
	}},
	{"places", [4]threshold{
		{30, "ultimate_explorer", "Ultimate Explorer", "Visited # unique places"},
		{20, "city_explorer", "City Explorer", "Visited # unique places"},
		{10, "local_navigator", "Local Navigator", "Visited # unique places"},
		{5, "place_explorer", "Place Explorer", "Visited # unique places"},
	}, [4]threshold{
		{200, "world_explorer", "World Explorer", "Visited # unique places"},
		{100, "globe_trotter", "Globe Trotter", "Visited # unique places"},
		{50, "city_navigator", "City Navigator", "Visited # unique places"},
		{25, "local_explorer", "Local Explorer", "Visited # unique places"},
	}},
	{"trips", [4]threshold{
		{100, "road_regular", "Road Regular", "Completed # trips"},
		{50, "frequent_flyer", "Frequent Flyer", "Completed # trips"},
		{30, "regular_traveler", "Regular Traveler", "Completed # trips"},
		{10, "getting_started", "Getting Started", "Completed # trips"},
	}, [4]threshold{
		{1000, "always_moving", "Always Moving", "Completed # trips"},
		{500, "road_regular", "Road Regular", "Completed # trips"},
		{300, "frequent_traveler", "Frequent Traveler", "Completed # trips"},
		{100, "regular_traveler", "Regular Traveler", "Completed # trips"},
	}},
	{"activeDays", [4]threshold{
		{25, "full_month", "Full Month", "Active # days"},
		{20, "mostly_active", "Mostly Active", "Active # days"},
		{15, "half_month", "Half Month", "Active # days"},
		{7, "active_week", "Active Week", "Active # days"},
	}, [4]threshold{
		{330, "year_round", "Year Round", "Active # days (90%)"},
		{270, "mostly_active", "Mostly Active", "Active # days (75%)"},
		{180, "half_year", "Half Year", "Active # days (50%)"},
		{90, "quarterly_active", "Quarterly Active", "Active # days (25%)"},
	}},
	{"epicJourney", [4]threshold{
		{500, "epic_adventure", "Epic Adventure", "Longest trip: # km"},
		{200, "road_trip", "Road Trip", "Longest trip: # km"},
		{100, "long_distance", "Long Distance", "Longest trip: # km"},
		{50, "day_trip", "Day Trip", "Longest trip: # km"},
	}, [4]threshold{
		{1000, "epic_voyage", "Epic Voyage", "Longest trip: # km"},
		{500, "long_journey", "Long Journey", "Longest trip: # km"},
		{300, "road_trip", "Road Trip", "Longest trip: # km"},
		{100, "weekend_trip", "Weekend Trip", "Longest trip: # km"},
	}},
}

// milestonesOf returns the highest milestone reached in each category, the best ones first.
func milestonesOf(m Metrics, places int, longestTrip int64, monthly bool) []Milestone {
	values := map[string]float64{"distance": m.Distance / 1000, "places": float64(places), "trips": float64(m.Trips), "activeDays": float64(m.ActiveDays), "epicJourney": float64(longestTrip) / 1000}
	reached, ranks := []Milestone{}, map[string]int{}
	for _, c := range categories {
		thresholds, period := c.yearly, "yearly"
		if monthly {
			thresholds, period = c.monthly, "monthly"
		}
		value := values[c.name]
		for rank, t := range thresholds {
			if value < t.least {
				continue
			}
			key, whole := "digest.milestone."+t.id, int64(math.Floor(value+0.5))
			ranks[c.name] = rank
			reached = append(reached, Milestone{
				ID: t.id, Icon: tiers[rank].icon, Tier: tiers[rank].name, Category: c.name,
				Title: problem.Message{Key: key + ".title", Parameters: map[string]any{}, Fallback: t.title},
				Description: problem.Message{Key: key + ".description." + period, Parameters: map[string]any{"value": whole},
					Fallback: strings.Replace(t.text, "#", strconv.FormatInt(whole, 10), 1)},
			})
			break
		}
	}
	slices.SortStableFunc(reached, func(a, b Milestone) int { return cmp.Compare(ranks[a.Category], ranks[b.Category]) })
	return reached
}
