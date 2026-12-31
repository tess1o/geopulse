package journey

import (
	"slices"
	"time"
)

// homeWindow is how long before and after a moment the nights count for where home is then.
const homeWindow = 90 * 24 * time.Hour

// homes tells where home is at moments that only go forward. It keeps the nights of the window, because adding them up for every stay
// of a long history takes too long.
type homes struct {
	stays            []Stay
	nights           []int
	state            []state
	zone             *time.Location
	places           map[string]*visited
	edge             []int // stays that are only partly in the window, or may be
	entered, started int   // so many stays begin before the end of the window, and before its start
}

type state int8

const (
	outside state = iota
	onEdge
	inside
	away // does not count for home
)

type visited struct {
	stays  []int // in the window, in order
	nights int   // of those inside
}

func newHomes(stays []Stay, zone *time.Location) *homes {
	h := &homes{stays: stays, zone: zone, state: make([]state, len(stays)), nights: make([]int, len(stays)), places: map[string]*visited{}}
	for i, s := range stays {
		h.nights[i] = nights(s.Start, s.End, zone)
	}
	return h
}

// at returns the place with the most nights around t, or nil when there is no night. t must not be before the one of the last call.
func (h *homes) at(t time.Time) *Place {
	from, to := t.Add(-homeWindow), t.Add(homeWindow)
	for ; h.entered < len(h.stays) && h.stays[h.entered].Start.Before(to); h.entered++ {
		if i := h.entered; h.state[i] != away && !h.stays[i].End.Before(from) {
			v := h.places[h.stays[i].Key()]
			if v == nil {
				v = &visited{}
				h.places[h.stays[i].Key()] = v
			}
			v.stays = append(v.stays, i)
			h.state[i], h.edge = onEdge, append(h.edge, i)
		}
	}
	for ; h.started < h.entered && h.stays[h.started].Start.Before(from); h.started++ {
		if i := h.started; h.state[i] == inside {
			h.places[h.stays[i].Key()].nights -= h.nights[i]
			h.state[i], h.edge = onEdge, append(h.edge, i)
		}
	}
	partly := map[string]int{}
	h.edge = slices.DeleteFunc(h.edge, func(i int) bool {
		s := &h.stays[i]
		switch {
		case h.state[i] != onEdge:
		case s.End.Before(from):
			h.leave(i, outside)
		case !s.Start.Before(from) && !s.End.After(to):
			h.state[i] = inside
			h.places[s.Key()].nights += h.nights[i]
		default:
			partly[s.Key()] += nights(later(s.Start, from), earlier(s.End, to), h.zone)
			return false
		}
		return true
	})
	return h.most(partly)
}

func (h *homes) most(partly map[string]int) *Place {
	var home string
	most := 0
	for key, v := range h.places {
		n := v.nights + partly[key]
		if n > most || n == most && n > 0 && v.stays[0] < h.places[home].stays[0] {
			home, most = key, n
		}
	}
	if most == 0 {
		return nil
	}
	members := h.places[home].stays
	latest := h.stays[members[len(members)-1]]
	return &Place{home, latest.Name, latest.Latitude, latest.Longitude}
}

// markAway takes a stay out of the nights at home for good.
func (h *homes) markAway(i int) {
	if h.state[i] == inside {
		h.places[h.stays[i].Key()].nights -= h.nights[i]
	}
	if h.state[i] == inside || h.state[i] == onEdge {
		h.leave(i, away)
	}
	h.state[i] = away
}

func (h *homes) leave(i int, to state) {
	h.state[i] = to
	key := h.stays[i].Key()
	v := h.places[key]
	at, _ := slices.BinarySearch(v.stays, i)
	v.stays = slices.Delete(v.stays, at, at+1)
	if len(v.stays) == 0 {
		delete(h.places, key)
	}
}
