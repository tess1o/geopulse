package label_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

const labels = "/timeline-labels"

var now = time.Now().UTC().Truncate(time.Second)

func days(n int) time.Time { return now.AddDate(0, 0, n) }

type label struct {
	ID                 int64
	Name, Source       string
	StartTime, EndTime time.Time
	Color              *string
	ShowAsPreset       bool
	IsActive           bool
}

func create(u *testkit.User, name string, from, to int) label {
	return testkit.JSON[label](u.Post(labels, M{"name": name, "startTime": days(from), "endTime": days(to), "color": "#FF6B6B"}).Want(201))
}

func names(r *testkit.Response) (names string) {
	for _, l := range testkit.JSON[[]label](r.Want(200)) {
		names += l.Name + " "
	}
	return names
}

func path(l label) string { return labels + "/" + strconv.FormatInt(l.ID, 10) }

func query(first, second string, from, to int) string {
	return "?" + first + "=" + days(from).Format(time.RFC3339) + "&" + second + "=" + days(to).Format(time.RFC3339)
}

func TestLabelsAreCreatedListedChangedAndDeleted(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	past, future := create(anna, "past", -10, -3), create(anna, "future", 30, 44)
	if past.Source != "manual" || past.IsActive || !past.ShowAsPreset || !future.StartTime.Equal(days(30)) || !future.EndTime.Equal(days(44)) {
		t.Errorf("got %+v and %+v", past, future)
	}
	if got := names(anna.Get(labels)); got != "future past " {
		t.Errorf("got %s", got)
	}
	if got := names(ben.Get(labels)); got != "" {
		t.Errorf("ben has %s", got)
	}
	// What is hidden stays hidden unless something else is sent. The color is always replaced.
	change := func(body M) label {
		body["name"], body["startTime"], body["endTime"] = "changed", days(60), days(67)
		return testkit.JSON[label](anna.Put(path(past), body).Want(200))
	}
	if got := change(M{"showAsPreset": false, "color": "#4ECDC4"}); got.ShowAsPreset || *got.Color != "#4ECDC4" || got.Name != "changed" || !got.EndTime.Equal(days(67)) {
		t.Errorf("got %+v", got)
	}
	if got := change(M{}); got.ShowAsPreset || got.Color != nil {
		t.Errorf("got %+v", got)
	}
	if got := change(M{"showAsPreset": true}); !got.ShowAsPreset {
		t.Errorf("got %+v", got)
	}
	if hidden := testkit.JSON[label](anna.Post(labels, M{"name": "x", "startTime": days(1), "endTime": days(2), "showAsPreset": false}).Want(201)); hidden.ShowAsPreset {
		t.Error("the label is a preset")
	}
	ben.Put(path(past), M{"name": "mine", "startTime": days(1), "endTime": days(2)}).WantProblem(400, "INVALID_TIMELINE_LABEL")
	ben.Delete(path(past)).WantProblem(400, "INVALID_TIMELINE_LABEL")
	anna.Delete(path(past)+"?mode=delete_everything").WantProblem(400, "INVALID_TIMELINE_LABEL_DELETE_MODE")
	anna.Delete(path(past)).Want(204)
	anna.Delete(path(past)).WantProblem(400, "INVALID_TIMELINE_LABEL")
}

func TestInvalidLabels(t *testing.T) {
	t.Parallel()
	anna := testkit.Start(t).User("anna")
	for name, c := range map[string]struct {
		change M
		code   string
	}{
		"end before the start": {M{"endTime": days(-20)}, "INVALID_TIMELINE_LABEL"},
		"no time at all":       {M{"endTime": days(-10)}, "INVALID_TIMELINE_LABEL"},
		"no end":               {M{"endTime": nil}, "INVALID_TIMELINE_LABEL"},
		"before 1970":          {M{"startTime": "1969-12-31T00:00:00Z"}, "INVALID_TIMELINE_LABEL"},
		"no start":             {M{"startTime": nil}, "VALIDATION_FAILED"},
		"no name":              {M{"name": " "}, "VALIDATION_FAILED"},
		"color":                {M{"color": "red"}, "VALIDATION_FAILED"},
	} {
		body := M{"name": "x", "startTime": days(-10), "endTime": days(-3)}
		for field, value := range c.change {
			body[field] = value
		}
		if p := testkit.JSON[M](anna.Post(labels, body).Want(400)); p["code"] != c.code {
			t.Errorf("%s: got %v", name, p)
		}
	}
}

func TestLabelsOfAPeriod(t *testing.T) {
	t.Parallel()
	anna := testkit.Start(t).User("anna")
	first, _ := create(anna, "first", -10, -5), create(anna, "second", -5, -3)
	for _, c := range []struct {
		from, to int
		want     string
	}{{-11, -1, "first second "}, {-9, -8, "first "}, {-5, -5, "first second "}, {-4, 9, "second "}, {-2, 9, ""}} {
		if got := names(anna.Get(labels + query("from", "to", c.from, c.to))); got != c.want {
			t.Errorf("%d to %d: got %s", c.from, c.to, got)
		}
	}
	overlaps := labels + "/check-overlaps"
	if got := names(anna.Get(overlaps + query("startTime", "endTime", -6, -4) + "&excludeId=" + strconv.FormatInt(first.ID, 10))); got != "second " {
		t.Errorf("got %s", got)
	}
	for _, path := range []string{labels + "?from=2025-01-01T00:00:00Z", labels + "?to=2025-01-01T00:00:00Z", labels + query("from", "to", 2, 1), labels + "?from=x&to=y",
		overlaps, overlaps + query("from", "to", 1, 2), overlaps + query("startTime", "endTime", 1, 1)} {
		anna.Get(path).WantProblem(400, "INVALID_TIMELINE_LABEL_RANGE")
	}
}

func TestALabelOwnTracksIsRecordingCannotBeChanged(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	anna.Get(labels + "/active").Want(204)
	l := create(anna, "walk", -1, 1)
	b.Exec(`UPDATE timeline_labels SET is_active = true, source = 'owntracks', end_time = NULL`)
	if got := testkit.JSON[label](anna.Get(labels + "/active").Want(200)); got.Name != "walk" || !got.IsActive {
		t.Errorf("got %+v", got)
	}
	anna.Put(path(l), M{"name": "x", "startTime": days(1), "endTime": days(2)}).WantProblem(400, "INVALID_TIMELINE_LABEL")
	anna.Delete(path(l)).WantProblem(400, "INVALID_TIMELINE_LABEL")
	b.Exec(`UPDATE timeline_labels SET is_active = false`)
	anna.Delete(path(l)).Want(204)
}

func TestATripFollowsTheLabelItWasMadeFrom(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	link := func(l label, status string) {
		b.Exec(`INSERT INTO trips (user_id, timeline_label_id, name, start_time, end_time, status) VALUES ($1, $2, 'trip', now(), now() + interval '1 day', $3)`, anna.ID, l.ID, status)
	}
	trip := func() string {
		return testkit.Value[string](b, `SELECT coalesce(string_agg(name || ' ' || status || ' ' || coalesce(color, '-') || ' ' || (timeline_label_id IS NOT NULL), ', '), '') FROM trips`)
	}
	l := create(anna, "label", -10, -3)
	link(l, "ACTIVE")
	for _, c := range []struct {
		from, to int
		want     string
	}{{-10, -3, "new COMPLETED #000000 true"}, {-1, 1, "new ACTIVE #000000 true"}, {1, 2, "new UPCOMING #000000 true"}} {
		anna.Put(path(l), M{"name": "new", "startTime": days(c.from), "endTime": days(c.to), "color": "#000000"}).Want(200)
		if got := trip(); got != c.want {
			t.Errorf("got %s, want %s", got, c.want)
		}
	}
	b.Exec(`UPDATE trips SET status = 'CANCELLED'`)
	anna.Put(path(l), M{"name": "again", "startTime": days(-1), "endTime": days(1)}).Want(200)
	if got := trip(); got != "again CANCELLED - true" {
		t.Errorf("got %s", got)
	}
	anna.Delete(path(l)).Want(204)
	if got := trip(); got != "again CANCELLED - false" {
		t.Errorf("got %s", got)
	}
	b.Exec(`DELETE FROM trips`)
	both := create(anna, "both", -10, -3)
	link(both, "COMPLETED")
	anna.Delete(path(both) + "?mode=DELETE_BOTH").Want(204)
	if got := trip(); got != "" {
		t.Errorf("got %s", got)
	}
}
