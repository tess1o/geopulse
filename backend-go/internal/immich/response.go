package immich

import "time"

const maxPhotos = 5000 // of an answer that has a limit

//openapi:schema ImmichPhotoSearchResponse
type Found struct {
	Photos    []Photo `json:"photos"`
	Total     int     `json:"totalCount"`
	Truncated bool    `json:"truncated,omitzero"`
}

// Limited are the first photos, with how many there are. A limit of 0 is none.
func (p Photos) Limited(limit int) Found {
	list := p.List
	if limit > 0 {
		list = list[:min(len(list), limit, maxPhotos)]
	}
	return Found{list, len(p.List), p.Truncated}
}

//openapi:schema ImmichConfigResponse
type connection struct {
	ServerURL *string `json:"serverUrl"`
	Enabled   bool    `json:"enabled"`
	APIKey    *string `json:"apiKey"`
}

//openapi:schema ImmichTimelineImportPreview
type planned struct {
	// Photos Immich returned for the request.
	Found int `json:"photosFound"`
	// Photos that become stays.
	Used int `json:"photosUsed"`
	// Photos left out, by reason.
	Skipped Skipped `json:"skipped"`
	// Number of planned stays.
	Count int `json:"stayCount"`
	// Days, in the user's time zone, that the stays fill.
	Days  int     `json:"daysFilled"`
	First *string `json:"firstDay" openapi:"as=LocalDate"`
	Last  *string `json:"lastDay" openapi:"as=LocalDate"`
	// The planned stays in time order, at most 500; stayCount has the total.
	Stays []plannedStay `json:"stays"` // the first ones
}

//openapi:schema Stay
type plannedStay struct {
	Start time.Time `json:"startTime"`
	// End of the stay; a short stay is extended to the minimum stay duration.
	End       time.Time `json:"endTime"`
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	Photos    int       `json:"photoCount"`
	// One of the stay's photos, for a thumbnail.
	PhotoID string `json:"photoId"` // one of them
}

func (p *Plan) answer() planned {
	a := planned{Found: p.Found, Skipped: p.Skipped, Count: len(p.Stays), Days: len(p.Days), Stays: []plannedStay{}}
	if len(p.Days) > 0 {
		a.First, a.Last = &p.Days[0], &p.Days[len(p.Days)-1]
	}
	for i, s := range p.Stays {
		a.Used += len(s.Photos)
		if i < maxListedStays {
			a.Stays = append(a.Stays, plannedStay{s.Start, s.End, s.Lat, s.Lon, len(s.Photos), s.Photos[0]})
		}
	}
	return a
}
