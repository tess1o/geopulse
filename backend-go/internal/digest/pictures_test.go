package digest

import (
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/immich"
)

func taken(id, at string) immich.Photo {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		panic(err)
	}
	return immich.Photo{ID: id, TakenAt: t}
}

func sized(p immich.Photo, width, height int) immich.Photo {
	p.Width, p.Height = &width, &height
	return p
}

func TestChoiceOfPhotos(t *testing.T) {
	favorite := sized(taken("favorite", "2025-07-10T18:00:00+03:00"), 1600, 1200)
	favorite.Favorite = new(true)
	rated := sized(taken("rated", "2025-07-10T09:00:00+03:00"), 1600, 1200)
	rated.Rating = new(4)
	ordinary := sized(taken("ordinary", "2025-07-10T12:00:00+03:00"), 1600, 1200)
	for name, c := range map[string]struct {
		photos []immich.Photo
		want   string
	}{
		"one of each day, spread over the period": {[]immich.Photo{taken("latest", "2025-07-30T18:00:00+03:00"), taken("duplicate", "2025-07-30T12:00:00+03:00"), taken("day-28", "2025-07-28T12:00:00+03:00"),
			taken("day-24", "2025-07-24T12:00:00+03:00"), taken("day-19", "2025-07-19T12:00:00+03:00"), taken("day-12", "2025-07-12T12:00:00+03:00"), taken("day-06", "2025-07-06T12:00:00+03:00"),
			taken("oldest", "2025-07-01T12:00:00+03:00")}, "oldest day-06 day-12 day-24 day-28 latest"},
		"a favorite":                 {[]immich.Photo{favorite, rated, ordinary}, "favorite"},
		"a rating":                   {[]immich.Photo{rated, ordinary}, "rated"},
		"no high and narrow picture": {[]immich.Photo{sized(taken("portrait", "2025-07-10T12:00:00+03:00"), 300, 1200), sized(taken("landscape", "2025-07-10T18:00:00+03:00"), 1600, 1200)}, "landscape"},
	} {
		var got []string
		for _, p := range memories(c.photos, time.UTC) {
			got = append(got, p.ID)
		}
		if text := strings.Join(got, " "); text != c.want {
			t.Errorf("%s: got %s", name, text)
		}
	}
}
