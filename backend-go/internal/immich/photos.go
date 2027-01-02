package immich

import (
	"cmp"
	"math"
	"slices"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
)

//openapi:schema ImmichPhotoDto
type Photo struct {
	ID        string    `json:"id"`
	Name      *string   `json:"originalFileName,omitzero"`
	TakenAt   time.Time `json:"takenAt,omitzero" openapi:"as=OffsetDateTime"` // zero when Immich does not know
	Latitude  *float64  `json:"latitude,omitzero"`
	Longitude *float64  `json:"longitude,omitzero"`
	Width     *int      `json:"width,omitzero"`
	Height    *int      `json:"height,omitzero"`
	Favorite  *bool     `json:"isFavorite,omitzero"`
	Rating    *int      `json:"rating,omitzero"`
	Thumbnail string    `json:"thumbnailUrl"`
	Preview   string    `json:"previewUrl"`
	Download  string    `json:"downloadUrl"`
}

// Photos are all of a query, or Truncated when there are too many.
type Photos struct {
	List      []Photo
	Truncated bool
}

const ownPhotos = "/api/v1/integrations/immich/photos/"

// At returns the photo with the addresses of its files below another path.
func (p Photo) At(path string) Photo {
	p.Thumbnail, p.Preview, p.Download = path+p.ID+"/thumbnail", path+p.ID+"/preview", path+p.ID+"/download"
	return p
}

func (a *asset) photo() Photo {
	p := Photo{ID: a.ID, Name: a.FileName, Width: a.Width, Height: a.Height, Favorite: a.Favorite}
	if a.CreatedAt != nil {
		p.TakenAt = a.CreatedAt.UTC()
	}
	if e := a.Exif; e != nil {
		p.Latitude, p.Longitude, p.Rating = e.Latitude, e.Longitude, e.Rating
		p.Width, p.Height = cmp.Or(p.Width, e.Width), cmp.Or(p.Height, e.Height)
	}
	return p.At(ownPhotos)
}

// chosen are the photos Immich cannot leave out itself: those of others, and those too far away.
func chosen(assets []asset, q Query) []Photo {
	photos := []Photo{}
	for i := range assets {
		a := &assets[i]
		if a.ID == "" || q.Owner != "" && a.OwnerID != q.Owner {
			continue
		}
		p := a.photo()
		if q.Near != nil && q.Radius != nil && (p.Latitude == nil || p.Longitude == nil || geo.Distance(q.Near.Lat, q.Near.Lon, *p.Latitude, *p.Longitude) > *q.Radius) {
			continue
		}
		photos = append(photos, p)
	}
	return photos
}

// latestFirst also removes what is there twice, because pages move when photos are added.
func latestFirst(photos []Photo) []Photo {
	slices.SortStableFunc(photos, func(a, b Photo) int { return b.TakenAt.Compare(a.TakenAt) })
	return once(photos)
}

func oldestFirst(photos []Photo) []Photo {
	photos = once(photos)
	slices.SortStableFunc(photos, func(a, b Photo) int {
		if a.TakenAt.IsZero() != b.TakenAt.IsZero() { // unknown times are last
			return cmp.Compare(btoi(a.TakenAt.IsZero()), btoi(b.TakenAt.IsZero()))
		}
		return a.TakenAt.Compare(b.TakenAt)
	})
	return photos
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func once(photos []Photo) []Photo {
	seen := map[string]bool{}
	return slices.DeleteFunc(photos, func(p Photo) bool {
		twice := seen[p.ID]
		seen[p.ID] = true
		return twice
	})
}

// spread picks photos at equal distances: the first, the last and some between.
func spread(photos []Photo, count int) []Photo {
	if len(photos) <= count {
		return photos
	}
	if count == 1 {
		return photos[len(photos)/2:][:1]
	}
	picked := make([]Photo, count)
	for i := range picked {
		picked[i] = photos[int(math.Floor(float64(i*(len(photos)-1))/float64(count-1)+.5))]
	}
	return picked
}

//openapi:schema ImmichPhotoMapMarkerDto
type Marker struct {
	Latitude  float64    `json:"latitude"`
	Longitude float64    `json:"longitude"`
	Count     int        `json:"count"`
	Latest    *time.Time `json:"latestTakenAt" openapi:"as=OffsetDateTime"`
	Single    *Photo     `json:"singlePhoto"` // when it is only one
}

//openapi:schema ImmichPhotoMapMarkersResponse
type Markers struct {
	Markers []Marker `json:"markers"`
	Total   int      `json:"totalPhotos"`
	Located int      `json:"geotaggedPhotos"`
}

// rounded is the place on the map a photo belongs to.
func rounded(lat, lon float64, decimals int) Position {
	factor := math.Pow10(decimals)
	round := func(v float64) float64 { return math.Floor(v*factor+.5) / factor }
	return Position{round(lat), round(lon)}
}

// markers expects the latest photo first.
func markers(photos []Photo, decimals int) Markers {
	m := Markers{Markers: []Marker{}, Total: len(photos)}
	places := map[Position]int{}
	for i := range photos {
		p := &photos[i]
		if p.Latitude == nil || p.Longitude == nil {
			continue
		}
		m.Located++
		at := rounded(*p.Latitude, *p.Longitude, decimals)
		n, known := places[at]
		if !known {
			n, places[at] = len(m.Markers), len(m.Markers)
			m.Markers = append(m.Markers, Marker{Latitude: at.Lat, Longitude: at.Lon, Single: p})
			if !p.TakenAt.IsZero() {
				m.Markers[n].Latest = &p.TakenAt
			}
		} else {
			m.Markers[n].Single = nil
		}
		m.Markers[n].Count++
	}
	return m
}

func atMarker(photos []Photo, at Position, decimals int) []Photo {
	found, place := []Photo{}, rounded(at.Lat, at.Lon, decimals)
	for _, p := range photos {
		if p.Latitude != nil && p.Longitude != nil && rounded(*p.Latitude, *p.Longitude, decimals) == place {
			found = append(found, p)
		}
	}
	return found
}
