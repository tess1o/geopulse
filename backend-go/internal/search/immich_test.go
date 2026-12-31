package search_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The search asks the Immich server of the user: for photos of days, and for photos that show something.
func TestDaysAndTheirPhotos(t *testing.T) {
	f := start(t, "America/New_York")
	status := 200
	photos := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if r.URL.Path == "/api/users/me" {
			io.WriteString(w, `{"id": "me"}`)
			return
		}
		fmt.Fprintf(w, `{"assets": {"count": 1, "nextPage": null, "items": [%s]}}`, photos)
	}))
	t.Cleanup(server.Close)
	photo := func(id, owner, at string) string {
		return fmt.Sprintf(`{"id": %q, "ownerId": %q, "type": "IMAGE", "originalFileName": "%s.jpg", "fileCreatedAt": %q}`, id, owner, id, at)
	}
	photos = strings.Join([]string{photo("lake", "me", "2025-03-10T03:59:59Z"), photo("of a partner", "you", "2025-03-08T12:00:00Z"), photo("day without data", "me", "2025-03-05T12:00:00Z")}, ",") // 23:59 of the 9th
	for _, day := range []string{"2025-03-07", "2025-03-08", "2025-03-09", "2025-03-10"} {
		f.note(f.u, "Note of "+day, day+"T15:00:00Z")
	}
	connect := func() {
		f.u.Put("/integrations/immich", M{"serverUrl": server.URL, "apiKey": "key", "enabled": true}).Want(204) // forgets what was answered before
	}
	connect()
	if c := fmt.Sprint(f.u.Get(path + "/capabilities").Want(200).Status); c != "200" {
		t.Error(c)
	}
	smart := f.find(M{"photos": M{"text": "lake"}, "hasNote": true}, "2025-03-09")
	if !smart.Approximate || smart.SourceStatus.Photos != "OK" {
		t.Errorf("got %+v", smart)
	}
	f.find(M{"photos": M{"text": "lake"}, "text": "of 2025-03-08"}) // all must fit
	f.find(M{"photos": M{"hasPhotos": true}}, "2025-03-09")
	f.find(M{"photos": M{"hasPhotos": false}}, "2025-03-10", "2025-03-08", "2025-03-07")

	body := string(f.u.Post(path, M{"query": M{"fromDate": "2025-03-07", "toDate": "2025-03-10"}}).Want(200).Body)
	if !strings.Contains(body, `"assetId":"lake"`) || strings.Contains(body, "of a partner") {
		t.Errorf("got %s", body)
	}

	for code, want := range map[int][2]string{401: {"AUTH_FAILED", "AUTH_FAILED"}, 503: {"UNAVAILABLE", "UNAVAILABLE"}} {
		status = code
		connect()
		if r := f.find(M{"photos": M{"text": "lake"}}); r.SourceStatus.Photos != want[0] || r.Approximate { // no days, because nobody knows which
			t.Errorf("%d: got %+v", code, r)
		}
		if r := f.find(M{"photos": M{"hasPhotos": false}}); r.SourceStatus.Photos != want[1] {
			t.Errorf("%d: got %+v", code, r)
		}
		if r := f.find(M{"fromDate": "2025-03-07", "toDate": "2025-03-10"}, "2025-03-10", "2025-03-09", "2025-03-08", "2025-03-07"); r.SourceStatus.Photos != want[1] { // photos are only an extra here
			t.Errorf("%d: got %+v", code, r)
		}
	}
}
