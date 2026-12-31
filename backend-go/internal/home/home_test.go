package home_test

import (
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func TestHomeContent(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	type tip struct {
		ID, Title, Icon string
		Links           []struct{ Label, URL string }
		Audiences       []string
	}
	get := func(query string) (c struct {
		Tips     []tip
		WhatsNew []struct {
			Version, Title, ReleaseURL string
			Highlights                 []string
		}
		Meta struct{ Source, UpdatedAt string }
	}) {
		return testkit.JSON[struct {
			Tips     []tip
			WhatsNew []struct {
				Version, Title, ReleaseURL string
				Highlights                 []string
			}
			Meta struct{ Source, UpdatedAt string }
		}](b.Anonymous().Get("/home-content" + query).Want(200))
	}
	english := get("")
	if len(english.Tips) == 0 || len(english.WhatsNew) == 0 || english.Meta.Source != "bundled" {
		t.Fatalf("got %+v", english)
	}
	for _, n := range english.WhatsNew {
		if n.Version == "" || n.Title == "" || n.ReleaseURL == "" || len(n.Highlights) == 0 {
			t.Errorf("not complete: %+v", n)
		}
	}
	for _, language := range []string{"de", "uk", "zh"} {
		other := get("?locale=" + language)
		if len(other.Tips) != len(english.Tips) || other.Tips[0].Title == english.Tips[0].Title {
			t.Errorf("%s: got %d tips like %q", language, len(other.Tips), other.Tips[0].Title)
		}
		for i, tip := range other.Tips {
			if e := english.Tips[i]; tip.ID != e.ID || tip.Icon != e.Icon || len(tip.Links) != len(e.Links) || tip.Audiences[0] != e.Audiences[0] {
				t.Errorf("%s: %+v is not %+v", language, tip, e)
			}
		}
	}
	for _, language := range []string{"nl", "xx"} {
		if other := get("?locale=" + language); other.Tips[0].Title != english.Tips[0].Title {
			t.Errorf("%s: got %q", language, other.Tips[0].Title)
		}
	}
}
