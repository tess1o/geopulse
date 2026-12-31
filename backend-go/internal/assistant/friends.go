package assistant

import (
	"cmp"
	"encoding/json/jsontext"
	"math"
	"slices"
	"strings"
	"time"
	"uuid"
)

type friend struct {
	ID             uuid.UUID      `json:"friendId"`
	Email          string         `json:"email"`
	Name           string         `json:"fullName"`
	SharesTimeline bool           `json:"friendSharesTimeline"`
	SharesLocation bool           `json:"friendSharesLiveLocation"`
	LastSeen       jsontext.Value `json:"lastSeen"`
	LastLocation   jsontext.Value `json:"lastLocation"`
}

// access is one of the two things friends can share.
type access struct {
	shared               func(*friend) bool
	show                 func(*friend) any
	none, choose, denied *failure
}

var (
	timelineAccess = access{
		shared: func(f *friend) bool { return f.SharesTimeline },
		show: func(f *friend) any {
			return map[string]any{"userId": f.ID, "email": f.Email, "fullName": f.Name, "timelineAccessGranted": f.SharesTimeline}
		},
		none:   fail("NO_FRIEND_TIMELINE_ACCESS", "None of your friends have shared timeline access with you."),
		choose: fail("FRIEND_SELECTION_REQUIRED", "Multiple friends shared timeline access. Specify which friend by email or full name."),
		denied: fail("TIMELINE_PERMISSION_DENIED", "Friend has not granted timeline access."),
	}
	liveAccess = access{
		shared: func(f *friend) bool { return f.SharesLocation },
		show: func(f *friend) any {
			return map[string]any{"friendId": f.ID, "email": f.Email, "fullName": f.Name, "liveLocationAccessGranted": f.SharesLocation, "lastSeen": f.LastSeen, "lastLocation": f.LastLocation}
		},
		none:   fail("NO_FRIEND_LIVE_ACCESS", "None of your friends have shared live location with you."),
		choose: fail("LIVE_FRIEND_SELECTION_REQUIRED", "Multiple friends shared live location. Specify which friend by email or full name."),
		denied: fail("LIVE_PERMISSION_DENIED", "Friend has not granted live location access."),
	}
)

func normal(text string) string { return strings.ToLower(strings.TrimSpace(text)) }

func (q *question) friends() ([]friend, error) {
	var all []friend
	if err := q.read("/friends", nil, &all); err != nil {
		return nil, err
	}
	slices.SortStableFunc(all, func(a, b friend) int {
		return cmp.Or(strings.Compare(normal(a.Name), normal(b.Name)), strings.Compare(normal(a.Email), normal(b.Email)))
	})
	return all, nil
}

func (a *access) list(friends []friend, most int) []any {
	shown := []any{}
	for i := range friends[:min(most, len(friends))] {
		shown = append(shown, a.show(&friends[i]))
	}
	return shown
}

func (q *question) friendsWith(a access) (any, error) {
	all, err := q.friends()
	if err != nil {
		return nil, err
	}
	return a.list(only(all, a.shared), len(all)), nil
}

func only(friends []friend, wanted func(*friend) bool) (some []friend) {
	for i := range friends {
		if wanted(&friends[i]) {
			some = append(some, friends[i])
		}
	}
	return some
}

// friend finds the friend a user means. A part of the name or the address is enough if it is of one friend only.
func (q *question) friend(target string, a access) (*friend, error) {
	const mostCandidates = 10
	wanted := normal(target)
	for _, sign := range []string{",", ";", "|", " and ", " & ", " plus "} {
		if strings.Contains(wanted, sign) {
			return nil, fail("MULTI_USER_NOT_SUPPORTED", "Multi-user friend queries are not supported in v1. Ask about one friend at a time.")
		}
	}
	all, err := q.friends()
	if err != nil {
		return nil, err
	}
	sharing := only(all, a.shared)
	if wanted == "" {
		switch len(sharing) {
		case 0:
			return nil, a.none
		case 1:
			return &sharing[0], nil
		}
		return nil, a.choose.with("candidates", a.list(sharing, mostCandidates))
	}
	found := only(all, func(f *friend) bool { return normal(f.Email) == wanted || normal(f.Name) == wanted })
	if len(found) == 0 {
		found = only(all, func(f *friend) bool {
			return strings.Contains(normal(f.Email), wanted) || strings.Contains(normal(f.Name), wanted)
		})
	}
	switch {
	case len(found) > 1:
		return nil, fail("AMBIGUOUS_FRIEND", "Multiple friends match that name. Specify email or full name more precisely.").
			with("targetUser", target).with("candidates", a.list(found, mostCandidates))
	case len(found) == 1 && !a.shared(&found[0]):
		return nil, a.denied.with("targetUser", target).with("friend", a.show(&found[0]))
	case len(found) == 1:
		return &found[0], nil
	}
	if strings.Contains(wanted, "@") {
		if exists, err := (store{q.db}).hasUser(q.ctx, wanted); err != nil {
			return nil, err
		} else if exists {
			return nil, fail("NOT_FRIEND", "That user exists but is not your friend.").with("targetUser", target)
		}
	}
	return nil, fail("FRIEND_NOT_FOUND", "Could not match that friend. Provide a more specific email or full name.").
		with("targetUser", target).with("candidates", a.list(sharing, mostCandidates))
}

func friendLocation(q *question) (any, error) {
	const live = 5 * time.Minute // a point is not older than that
	target := q.text("targetUser")
	if q.err != nil {
		return nil, q.err
	}
	f, err := q.friend(target, liveAccess)
	if err != nil {
		return nil, err
	}
	var point struct {
		Time      *time.Time `json:"timestamp"`
		Latitude  float64    `json:"latitude"`
		Longitude float64    `json:"longitude"`
		Accuracy  *float64   `json:"accuracy"`
		Altitude  *float64   `json:"altitude"`
		Velocity  *float64   `json:"velocity"`
	}
	nowhere := fail("LIVE_LOCATION_NOT_FOUND", "No live location found for this friend right now.").with("friend", liveAccess.show(f))
	if err := q.read("/friends/"+f.ID.String()+"/location", nil, &point); err != nil {
		return nil, ifMissing(err, nowhere)
	}
	if point.Time == nil {
		return nil, nowhere
	}
	age := max(0, time.Since(*point.Time))
	return map[string]any{"friendId": f.ID, "email": f.Email, "fullName": f.Name, "locationName": f.LastLocation, "timestamp": point.Time,
		"secondsAgo": int64(math.Floor(age.Seconds())), "liveNow": age <= live, "stale": age > live,
		"latitude": point.Latitude, "longitude": point.Longitude, "accuracy": point.Accuracy, "altitude": point.Altitude, "speedKmh": point.Velocity}, nil
}
