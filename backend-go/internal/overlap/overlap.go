// Package overlap has the conditions that keep queries for a period from reading the whole history of a user.
//
// "timestamp < @from AND timestamp + duration > @from" finds what was going on already when the period began, but PostgreSQL has to look at everything
// before it. Only the latest event before the period would not do: events can overlap. None that lasts until @from began earlier than the longest one of the
// user lasts, and an index finds how long that is (V36.111.0).
package overlap

// Each is the earliest start of an event that can last until @from. The queries have the parameters @user and @from.
const (
	EarliestStay = `(@from::timestamptz - (SELECT coalesce(max(longest.stay_duration), 0) FROM timeline_stays longest WHERE longest.user_id = @user) * interval '1 second')`
	EarliestTrip = `(@from::timestamptz - (SELECT coalesce(max(longest.trip_duration), 0) FROM timeline_trips longest WHERE longest.user_id = @user) * interval '1 second')`
	EarliestGap  = `(@from::timestamptz - (SELECT coalesce(max(extract(epoch FROM longest.end_time - longest.start_time)), 0) FROM timeline_data_gaps longest WHERE longest.user_id = @user) * interval '1 second')`
)
