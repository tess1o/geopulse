package immich

import "time"

const maxPhotos = 5000 // of an answer that has a limit

type found struct {
	Photos    []Photo `json:"photos"`
	Total     int     `json:"totalCount"`
	Truncated bool    `json:"truncated,omitzero"`
}

// Limited are the first photos, with how many there are. A limit of 0 is none.
func (p Photos) Limited(limit int) found {
	list := p.List
	if limit > 0 {
		list = list[:min(len(list), limit, maxPhotos)]
	}
	return found{list, len(p.List), p.Truncated}
}

type connection struct {
	ServerURL *string `json:"serverUrl"`
	Enabled   bool    `json:"enabled"`
	APIKey    *string `json:"apiKey"`
}

type planned struct {
	Found   int           `json:"photosFound"`
	Used    int           `json:"photosUsed"`
	Skipped Skipped       `json:"skipped"`
	Count   int           `json:"stayCount"`
	Days    int           `json:"daysFilled"`
	First   *string       `json:"firstDay"`
	Last    *string       `json:"lastDay"`
	Stays   []plannedStay `json:"stays"` // the first ones
}

type plannedStay struct {
	Start     time.Time `json:"startTime"`
	End       time.Time `json:"endTime"`
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	Photos    int       `json:"photoCount"`
	PhotoID   string    `json:"photoId"` // one of them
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
