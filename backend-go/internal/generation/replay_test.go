package generation_test

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// However the points of a day arrive, the timeline must be the same in the end as when all of it is rebuilt at once.

var thursday = time.Date(2026, 9, 3, 0, 0, 0, 0, time.UTC)

// parallel runs a test for each value with a backend of its own.
func parallel[T any](t *testing.T, values []T, test func(t *testing.T, b *testkit.Backend, value T)) {
	for _, v := range values {
		t.Run(fmt.Sprint(v), func(t *testing.T) {
			t.Parallel()
			// A rebuild needs two connections. The backend limits how many run at once, but tests that update several users do not.
			b := testkit.Start(t, testkit.Env{"GEOPULSE_DB_POOL_MAX_SIZE": "20"})
			b.Geocoder.Streets()
			test(t, b, v)
		})
	}
}

func shuffled(requests [][]testkit.Message, seed int64) [][]testkit.Message {
	rand.New(rand.NewSource(seed)).Shuffle(len(requests), func(i, j int) { requests[i], requests[j] = requests[j], requests[i] })
	return requests
}

func TestRealDays(t *testing.T) {
	t.Parallel()
	parallel(t, []string{"627", "632"}, func(t *testing.T, b *testkit.Backend, issue string) {
		day := b.Recording(issue).WithoutBoats()
		if want := map[string]int{"627": 246, "632": 163}[issue]; len(day.Messages) != want {
			t.Fatalf("%d points, want %d", len(day.Messages), want)
		}
		half := len(day.Messages) / 2
		var newestFirst [][]testkit.Message
		for part := range slices.Chunk(day.Messages, 25) {
			newestFirst = append([][]testkit.Message{part}, newestFirst...)
		}
		var held, live []testkit.Message // of a device that was offline during a drive in the morning
		for _, m := range day.Messages {
			if at := m.Time.Format("15:04"); at >= "05:30" && at < "06:30" {
				held = append(held, m)
			} else {
				live = append(live, m)
			}
		}
		for name, requests := range map[string][][]testkit.Message{
			"every minute":            testkit.Uploads(day.Messages, time.Minute),
			"every quarter":           testkit.Uploads(day.Messages, 15*time.Minute),
			"every hour":              testkit.Uploads(day.Messages, time.Hour),
			"the first half later":    append(testkit.Uploads(day.Messages[half:], 5*time.Minute), day.Messages[:half]),
			"newest first":            newestFirst,
			"a part of it later":      append(testkit.Uploads(live, 5*time.Minute), held),
			"in random order":         shuffled(testkit.Uploads(day.Messages, 5*time.Minute), 1),
			"in another random order": shuffled(testkit.Uploads(day.Messages, 5*time.Minute), 2),
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				u := day.NewUser(b, strings.ReplaceAll(name, " ", "-"))
				u.Replay(requests)
				u.WantAsRebuilt()
				if len(u.Stays()) < 3 {
					t.Errorf("only %d stays", len(u.Stays()))
				}
			})
		}
	})
}

func TestRunsWithoutNewPointsChangeNothing(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	day := b.Recording("627").WithoutBoats()
	u := day.NewUser(b, "anna")
	ids := func() string {
		return testkit.Value[string](b, `SELECT coalesce(string_agg(id::text, ' ' ORDER BY id), '') FROM timeline_stays`)
	}
	requests := testkit.Uploads(day.Messages, 30*time.Minute)
	for _, r := range requests {
		u.Deliver(r)
		if !u.Update() {
			t.Fatal("nothing was rebuilt after new points")
		}
		timeline, stays := u.Timeline(), ids()
		if u.Update() || u.Update() {
			t.Fatal("something was rebuilt without new points")
		}
		if u.Timeline() != timeline || ids() != stays {
			t.Fatal("the timeline has changed without new points")
		}
	}
	// A phone that got no answer sends everything again
	timeline, stays := u.Timeline(), ids()
	for _, r := range requests {
		u.Deliver(r)
		if u.Update() {
			t.Fatal("something was rebuilt for points that were there")
		}
	}
	if u.Timeline() != timeline || ids() != stays {
		t.Error("the timeline has changed for points that were there")
	}
}

func TestSyntheticDays(t *testing.T) {
	t.Parallel()
	user := func(b *testkit.Backend) *testkit.User {
		u := b.User("anna")
		u.NamedAreas()
		return u
	}
	t.Run("as they happen", func(t *testing.T) {
		t.Parallel()
		parallel(t, []int64{11, 12, 13, 14}, func(t *testing.T, b *testkit.Backend, seed int64) {
			u := user(b)
			u.Replay(testkit.Uploads(testkit.Days(seed, thursday, 4), 10*time.Minute))
			u.WantAsRebuilt()
			if n := len(u.Stays()); n <= 8 {
				t.Errorf("only %d stays", n)
			}
		})
	})
	t.Run("some parts late", func(t *testing.T) {
		t.Parallel()
		parallel(t, []int64{21, 22, 23, 24}, func(t *testing.T, b *testkit.Backend, seed int64) {
			random, u := rand.New(rand.NewSource(seed)), user(b)
			var held [][]testkit.Message
			for _, r := range testkit.Uploads(testkit.Days(seed, thursday, 4), 10*time.Minute) {
				if random.Intn(8) == 0 {
					held = append(held, r)
					continue
				}
				u.Deliver(r)
				if random.Intn(10) == 0 {
					for _, late := range held {
						u.Deliver(late)
					}
					held = nil
				}
				u.Update()
			}
			for _, late := range held {
				u.Deliver(late)
			}
			u.Update()
			u.WantAsRebuilt()
		})
	})
	t.Run("friday after saturday", func(t *testing.T) {
		t.Parallel()
		parallel(t, []int64{31, 32, 33}, func(t *testing.T, b *testkit.Backend, seed int64) {
			var friday, others []testkit.Message
			for _, m := range testkit.Days(seed, thursday, 4) {
				if m.Time.Weekday() == time.Friday {
					friday = append(friday, m)
				} else {
					others = append(others, m)
				}
			}
			u := user(b)
			u.Replay(append(testkit.Uploads(others, 30*time.Minute), friday))
			u.WantAsRebuilt()
		})
	})
	t.Run("in random order", func(t *testing.T) {
		t.Parallel()
		parallel(t, []int64{41, 42, 43}, func(t *testing.T, b *testkit.Backend, seed int64) {
			u := user(b)
			u.Replay(shuffled(testkit.Uploads(testkit.Days(seed, thursday, 4), time.Hour), seed))
			u.WantAsRebuilt()
		})
	})
	t.Run("faster than the regular job", func(t *testing.T) {
		t.Parallel()
		parallel(t, []int64{51}, func(t *testing.T, b *testkit.Backend, seed int64) {
			u := user(b)
			for i, r := range testkit.Uploads(testkit.Days(seed, thursday, 4), 15*time.Minute) {
				u.Deliver(r)
				if i%7 == 6 {
					u.Update()
				}
			}
			u.Update()
			u.WantAsRebuilt()
		})
	})
}

// What the user sees must be right at any moment, not only at the end.
func TestEveryRunMakesWhatARebuildMakes(t *testing.T) {
	t.Parallel()
	parallel(t, []string{"627", "61", "62"}, func(t *testing.T, b *testkit.Backend, name string) {
		var live, twin *testkit.User
		var messages []testkit.Message
		if name == "627" {
			day := b.Recording(name).WithoutBoats()
			live, twin, messages = day.NewUser(b, "live"), day.NewUser(b, "twin"), day.Messages
		} else {
			live, twin, messages = b.User("live"), b.User("twin"), testkit.Days(int64(name[1]-'0'), thursday, 4)
			live.NamedAreas()
			twin.NamedAreas()
		}
		// The IDs of favorites are different for the two users
		contents := func(u *testkit.User) string {
			return testkit.Value[string](b, `SELECT coalesce(string_agg(line, E'\n' ORDER BY line), '') FROM (
				SELECT concat_ws(' ', timestamp, 'stay', stay_duration, location_name, st_astext(location), explanation) AS line FROM timeline_stays WHERE user_id = $1
				UNION ALL SELECT concat_ws(' ', timestamp, 'trip', trip_duration, movement_type, distance_meters, explanation) FROM timeline_trips WHERE user_id = $1
				UNION ALL SELECT concat_ws(' ', start_time, 'gap', CASE WHEN end_time < now() - interval '1 hour' THEN end_time END) FROM timeline_data_gaps WHERE user_id = $1) l`, u.ID)
		}
		for _, r := range testkit.Uploads(messages, time.Hour) {
			live.Deliver(r)
			live.Update()
			twin.Deliver(r)
			twin.Rebuild()
			if got, want := contents(live), contents(twin); got != want {
				t.Fatalf("after %s:\n%s\n\nrebuilt:\n%s", r[len(r)-1].Time, got, want)
			}
		}
	})
}
