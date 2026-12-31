package insight

import (
	"context"
	"fmt"
	"math"
	"time"
)

// goal is a badge somebody can earn.
type goal struct {
	id, title, icon, text string
	least                 int // for those that can be reached in several steps
}

// result is how far a user is. What is nil is not shown.
type result struct {
	Earned                    bool
	Date                      *time.Time // a day at midnight in UTC
	Current, Target, Progress *int
}

// counted is for badges with a number to reach.
func counted(current, target int) result {
	return result{Earned: current >= target, Current: &current, Target: &target, Progress: new(min(100, max(0, current)*100/target))}
}

func (r result) on(day *time.Time) result {
	if r.Earned && day != nil {
		r.Date = new(day.UTC().Truncate(24 * time.Hour))
	}
	return r
}

// group are badges that follow from the same measurement, which is made once for all of them.
type group struct {
	goals   []goal
	measure func(context.Context, store) (func(goal) result, error)
}

var groups = []group{
	{[]goal{
		{"cites_visited_3", "City Starter", "🏙️", "Visit 3+ cities", 3},
		{"cites_visited_10", "Globe Trotter", "🌍", "Visit 10+ cities", 10},
		{"cites_visited_20", "World Explorer", "🧳️", "Visit 20+ cities", 20},
		{"cites_visited_50", "Urban Nomad", "🏛️", "Visit 50+ cities", 50},
		{"cites_visited_100", "City Collector", "🌆", "Visit 100+ cities", 100},
		{"cites_visited_200", "Metropolis Conqueror", "🌃", "Visit 200+ cities", 200},
	}, func(ctx context.Context, s store) (func(goal) result, error) {
		r, err := s.regions(ctx)
		return func(g goal) result { return counted(len(r.Cities), g.least) }, err
	}},
	{[]goal{
		{"country_visited_2", "Border Crosser", "🌐", "Visit 2+ countries", 2},
		{"country_visited_5", "Country Collector", "✈️", "Visit 5+ countries", 5},
		{"country_visited_10", "International Explorer", "🗺️", "Visit 10+ countries", 10},
		{"country_visited_20", "Passport Veteran", "📔", "Visit 20+ countries", 20},
		{"country_visited_50", "World Citizen", "🌏", "Visit 50+ countries", 50},
	}, func(ctx context.Context, s store) (func(goal) result, error) {
		r, err := s.regions(ctx)
		return func(g goal) result { return counted(len(r.Countries), g.least) }, err
	}},
	{[]goal{
		{"local_legend", "Local Legend", "🏆", "Visit the same place 10 times", 10},
		{"local_explorer", "Local Explorer", "🏠️", "Discover 25 places in your area", 25},
	}, func(ctx context.Context, s store) (func(goal) result, error) {
		places, visits, err := s.places(ctx)
		return func(g goal) result {
			if g.id == "local_legend" {
				return counted(visits, g.least)
			}
			if places >= g.least { // since when is not known
				return result{Earned: true}.on(new(time.Now().UTC()))
			}
			return counted(places, g.least)
		}, err
	}},
	{[]goal{
		{"total_distance_1000", "Road Warrior", "🚗", "Travel 1,000+ km total", 1_000},
		{"total_distance_10000", "Continental Cruiser", "🌏", "Travel 10,000+ km total", 10_000},
		{"total_distance_50000", "Transcontinental Traveler", "🌎", "Travel 50,000+ km total", 50_000},
		{"total_distance_100000", "Global Nomad", "✈️", "Travel 100,000+ km total", 100_000},
		{"total_distance_500_000", "Planet Circler", "🛰️", "Travel 500,000+ km total", 500_000},
		{"total_distance_1_000_000", "Million Mile Master", "🚀", "Travel 1,000,000+ km total", 1_000_000},
	}, func(ctx context.Context, s store) (func(goal) result, error) {
		meters, err := s.distance(ctx)
		return func(g goal) result { return counted(int(meters/1000), g.least) }, err
	}},
	{[]goal{
		{"target_trip_distance_42195", "Marathon Runner", "🏃‍♂️", "Complete a trip of 42+ km", 42},
		{"target_trip_distance_100", "Century Rider", "💯", "Complete a trip of 100+ km", 100},
		{"target_trip_distance_500", "Long Distance", "🛣️", "Travelled 500km in a single trip", 500},
	}, func(ctx context.Context, s store) (func(goal) result, error) {
		meters, at, err := s.most(ctx, "distance_meters")
		return func(g goal) result { return counted(meters/1000, g.least).on(at) }, err
	}},
	{[]goal{{"long_hauler", "Long Hauler", "🚛", "Complete a trip lasting 4+ hours", 240}}, func(ctx context.Context, s store) (func(goal) result, error) {
		seconds, at, err := s.most(ctx, "trip_duration")
		return func(g goal) result {
			r := counted(seconds/60, g.least).on(at)
			r.Progress = new(min(100, seconds*100/(60*g.least)))
			return r
		}, err
	}},
	{[]goal{{"first_steps", "First Steps", "👣", "Complete your first trip (≥1 km)", 1000}}, func(ctx context.Context, s store) (func(goal) result, error) {
		at, err := s.firstTrip(ctx, 1000)
		return func(goal) result { return result{Earned: at != nil}.on(at) }, err
	}},
	typed("FLIGHT", "✈️", "flight", "Flight"),
	typed("TRAIN", "🚆", "train", "Train"),
	{[]goal{
		{"time_of_day_early_bird", "Early Bird", "🌅", "Start a trip before 6:00 AM", 0},
		{"time_of_day_midnight_move", "Midnight Move", "🌙", "Start a trip between midnight and 5:00 AM", 0},
		{"time_of_day_night_owl", "Night Owl", "🦉", "Start a trip after 10:00 PM", 0},
	}, func(ctx context.Context, s store) (func(goal) result, error) {
		first, err := s.firstAtHours(ctx)
		return func(g goal) result {
			at := map[string]*time.Time{"time_of_day_early_bird": first.Before6, "time_of_day_midnight_move": first.Before5, "time_of_day_night_owl": first.From22}[g.id]
			return result{Earned: at != nil}.on(at)
		}, err
	}},
	{[]goal{{"daily_driver", "Daily Driver", "🚙", "Travel 50+ km in a single day", 50_000}, {"busy_bee", "Busy Bee", "🐝", "Take 50 trips within one month", 50}},
		func(ctx context.Context, s store) (func(goal) result, error) {
			meters, trips, month, err := s.busiest(ctx)
			return func(g goal) result {
				if g.id == "daily_driver" {
					return counted(meters, g.least)
				}
				return counted(trips, g.least).on(month)
			}, err
		}},
	{[]goal{
		{"daily_habit_10", "Daily Habit Starter", "📅", "Travel every day for 10 consecutive days", 10},
		{"daily_habit_30", "Daily Habit Adept", "📆", "Travel every day for 30 consecutive days", 30},
		{"daily_habit_60", "Daily Habit Master", "🗓️", "Travel every day for 60 consecutive days", 60},
		{"daily_habit_120", "Daily Habit Champion", "🏆", "Travel every day for 120 consecutive days", 120},
		{"daily_habit_365", "Daily Habit Legend", "👑", "Travel every day for 365 consecutive days", 365},
	}, func(ctx context.Context, s store) (func(goal) result, error) {
		days, start, err := s.streak(ctx, "timeline_trips")
		return func(g goal) result { return counted(days, g.least).on(start) }, err
	}},
	{[]goal{{"track_data_week_1", "Week Streak", "⏰", "Track trips for 7 consecutive days", 7}}, func(ctx context.Context, s store) (func(goal) result, error) {
		days, start, err := s.streak(ctx, "gps_points")
		return func(g goal) result { return result{Earned: days >= g.least}.on(start) }, err
	}},
	{[]goal{{"first_month", "First Month Complete!", "🎉", "Successfully tracked for 30 days", 30}}, func(ctx context.Context, s store) (func(goal) result, error) {
		days, start, err := s.tracked(ctx)
		return func(g goal) result { return result{Earned: days >= g.least}.on(start) }, err
	}},
	{[]goal{
		{"speed_deamon_150", "Speed Deamon", "🏃", "Max speed of 150 km/h", 150},
		{"speed_deamon_200", "Lightning Fast", "🏃", "Max speed of 200 km/h", 200},
	}, func(ctx context.Context, s store) (func(goal) result, error) {
		speed, err := s.highestSpeed(ctx)
		return func(g goal) result { return counted(speed, g.least) }, err
	}},
	{[]goal{
		{"weather_first_sample", "Weather Witness", "🌤️", "Collect your first weather sample", 1},
		{"weather_rain_traveler", "Rain Traveler", "🌧️", "Collect 10 rainy weather samples", 10},
		{"weather_heatwave", "Heatwave Explorer", "🔥", "Record a weather sample at 30 C or warmer", 30},
		{"weather_frost_walker", "Frost Walker", "❄️", "Record a weather sample at 0 C or colder", 1},
		{"weather_four_seasons", "Four Seasons", "🍂", "Collect weather samples in all four seasons", 4},
	}, func(ctx context.Context, s store) (func(goal) result, error) {
		w, err := s.weatherFirsts(ctx)
		return func(g goal) result {
			switch g.id {
			case "weather_first_sample":
				return counted(min(w.Samples, g.least), g.least).on(w.First)
			case "weather_rain_traveler":
				return counted(min(w.Rainy, g.least), g.least).on(w.TenthRainy)
			case "weather_frost_walker":
				if w.FirstFrost == nil {
					return counted(0, g.least)
				}
				return counted(1, g.least).on(w.FirstFrost)
			case "weather_four_seasons":
				return counted(w.Seasons, g.least).on(w.AllSeasons)
			}
			var warmest float64
			if w.Highest != nil {
				warmest = *w.Highest
			}
			r := counted(int(math.Floor(warmest+0.5)), g.least)
			r.Earned = w.FirstHeat != nil // 29.6 is shown as 30, but is not enough
			return r.on(w.FirstHeat)
		}, err
	}},
}

func typed(movement, icon, name, title string) group {
	return group{[]goal{
		{name + "_trips_1", "First " + title, icon, fmt.Sprintf("Complete your first %s trip", name), 1},
		{name + "_trips_5", "5 " + title + " Trips", icon, fmt.Sprintf("Complete 5 %s trips", name), 5},
		{name + "_trips_10", "10 " + title + " Trips", icon, fmt.Sprintf("Complete 10 %s trips", name), 10},
	}, func(ctx context.Context, s store) (func(goal) result, error) {
		count, times, err := s.firstOfType(ctx, movement, 10)
		return func(g goal) result {
			r := counted(count, g.least)
			if r.Earned {
				r = r.on(&times[g.least-1])
			}
			return r
		}, err
	}}
}
