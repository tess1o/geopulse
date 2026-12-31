package immich

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/remember"
)

// fake is an Immich server that answers the requests with these texts in turn, and keeps the requests.
type fake struct {
	*Library
	answers  []string
	requests []string
}

func newFake(t *testing.T, answers ...string) *fake {
	f := &fake{answers: answers}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.UnmarshalRead(r.Body, &body)
		text, _ := json.Marshal(body, json.Deterministic(true))
		f.requests = append(f.requests, r.Method+" "+r.URL.Path+" "+r.Header.Get("x-api-key")+" "+string(text))
		if len(f.answers) == 0 {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		answer := f.answers[0]
		f.answers = f.answers[1:]
		if status, to, ok := strings.Cut(answer, " to "); ok {
			w.Header().Set("Location", to)
			answer = status
		}
		var status int
		if n, _ := fmt.Sscan(answer, &status); n == 1 {
			w.WriteHeader(status)
			fmt.Fprint(w, "a secret of the server")
			return
		}
		fmt.Fprint(w, answer)
	}))
	t.Cleanup(server.Close)
	s := &Service{client: newClient(5 * time.Second), found: remember.New[searched, Photos](time.Minute, 10)}
	f.Library = &Library{service: s, server: s.client.server(server.URL+"/some/path", "key"), UserID: uuid.New()}
	return f
}

func assets(more string, ids ...string) string {
	var items []string
	for i, id := range ids {
		owner := "me"
		if strings.HasPrefix(id, "partner") {
			owner = "partner"
		}
		items = append(items, fmt.Sprintf(`{"id":%q,"ownerId":%q,"originalFileName":"%s.jpg","fileCreatedAt":"2025-03-10T12:00:%02d.000+00:00","unknown":1}`, id, owner, id, i))
	}
	return fmt.Sprintf(`{"albums":{},"assets":{%s"items":[%s]}}`, more, strings.Join(items, ","))
}

var from, to = time.Date(2025, 3, 10, 0, 0, 0, 0, time.UTC), time.Date(2025, 3, 11, 0, 0, 0, 0, time.UTC)

func names(p Photos) string {
	var names []string
	for _, photo := range p.List {
		names = append(names, photo.ID)
	}
	return strings.Join(names, " ")
}

func TestAllPagesAreLoadedOnce(t *testing.T) {
	f := newFake(t, assets(`"nextPage":"2","count":3,`, "a", "partner", "b"), assets(`"nextPage":3,`, "b", "c"), assets(`"nextPage":null,`, "d"))
	for range 2 {
		found, err := f.Owned(t.Context(), "me", from, to)
		if err != nil || names(found) != "b c a d" || found.Truncated {
			t.Errorf("got %s, %v", names(found), err)
		}
	}
	const period = `"takenAfter":"2025-03-10T00:00:00Z","takenBefore":"2025-03-11T00:00:00Z","type":"IMAGE","withExif":true}`
	want := []string{`POST /api/search/metadata key {` + period, `POST /api/search/metadata key {"page":2,"size":3,` + period, `POST /api/search/metadata key {"page":3,"size":3,` + period}
	if got := strings.Join(f.requests, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("got %s", got)
	}
}

func TestOldVersionsSayOnlyHowManyThereAre(t *testing.T) {
	f := newFake(t, assets(`"total":3,"count":2,`, "a", "b"), assets(`"total":3,"count":1,`, "c"))
	if found, err := f.Owned(t.Context(), "me", from, to); err != nil || len(found.List) != 3 || len(f.requests) != 2 {
		t.Errorf("got %s, %v with %d requests", names(found), err, len(f.requests))
	}
	f = newFake(t, assets(`"total":3,"count":2,`, "a", "b"), assets(`"total":3,`))
	if found, err := f.Owned(t.Context(), "me", from, to); err != nil || len(found.List) != 2 {
		t.Errorf("got %s, %v", names(found), err)
	}
}

func TestBrokenAnswersAreNoAbsenceOfPhotos(t *testing.T) {
	for _, answer := range []string{`{}`, `{"assets":{}}`, `{"assets":{"items":null}}`, `[]`, `<html>`, `null`} {
		f := newFake(t, answer, assets("", "a"))
		if _, err := f.Owned(t.Context(), "me", from, to); err != errNotImmich {
			t.Errorf("%s: %v", answer, err)
		}
		if found, err := f.Owned(t.Context(), "me", from, to); err != nil || names(found) != "a" {
			t.Errorf("the failure of %s was remembered: %v", answer, err)
		}
	}
	f := newFake(t, "503")
	if _, err := f.Owned(t.Context(), "me", from, to); err != StatusError(503) || strings.Contains(err.Error(), "secret") {
		t.Error(err)
	}
}

func TestOwnerAndSmartSearch(t *testing.T) {
	f := newFake(t, `{"id":"me"}`, `{"id":""}`, assets(`"nextPage":"2",`, "partner", "b", "a"), assets(`"nextPage":"2",`), "401")
	if owner, err := f.Owner(t.Context()); owner != "me" || err != nil {
		t.Error(owner, err)
	}
	if _, err := f.Owner(t.Context()); err != errNotImmich {
		t.Error(err)
	}
	photos, more, err := f.Smart(t.Context(), "me", "sea", from, to, 1, 200)
	if err != nil || !more || names(Photos{List: photos}) != "b a" {
		t.Error(photos, more, err)
	}
	if _, more, err := f.Smart(t.Context(), "me", "sea", time.Time{}, time.Time{}, 1, 1); more || err != nil {
		t.Error("an empty page is the last one", err)
	}
	if _, _, err := f.Smart(t.Context(), "me", "sea", from, to, 1, 200); err != StatusError(401) {
		t.Error(err)
	}
	if want := `POST /api/search/smart key {"page":1,"query":"sea","size":1,"type":"IMAGE","withExif":true}`; f.requests[3] != want {
		t.Errorf("got %s", f.requests[3])
	}
}

func TestASearchDoesNotFollowRedirects(t *testing.T) {
	f := newFake(t, "302 to /elsewhere", "302 to /elsewhere", `{"id":"me"}`)
	if _, err := f.Owned(t.Context(), "me", from, to); err != StatusError(302) || len(f.requests) != 1 {
		t.Error(err, f.requests)
	}
	if owner, err := f.Owner(t.Context()); owner != "me" || err != nil {
		t.Error(owner, err)
	}
}
