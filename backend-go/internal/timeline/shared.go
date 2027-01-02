package timeline

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/gps"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

type Paths interface {
	Path(ctx context.Context, userID uuid.UUID, from, to time.Time, simplified bool) (*gps.Path, error)
}

//openapi:schema MultiUserTimelineDTO
type comparison struct {
	RequestingUserID uuid.UUID        `json:"requestingUserId"`
	Timelines        []sharedTimeline `json:"timelines"`
	Start            time.Time        `json:"startTime"`
	End              time.Time        `json:"endTime"`
	GeneratedAt      time.Time        `json:"generatedAt"`
}

type sharedProfile struct {
	UserID   uuid.UUID `json:"userId"`
	FullName string    `json:"fullName"`
	Email    string    `json:"email"`
	Avatar   *string   `json:"avatar"`
}

//openapi:schema UserTimelineDTO
type sharedTimeline struct {
	sharedProfile
	Color    string            `json:"assignedColor"`
	Timeline *Timeline         `json:"timeline"`
	Segments [][]gps.PathPoint `json:"pathSegments"`
	Stats    sharedStats       `json:"stats"`
}

//openapi:schema TimelineStats
type sharedStats struct {
	Stays    int   `json:"totalStays"`
	Trips    int   `json:"totalTrips"`
	DataGaps int   `json:"totalDataGaps"`
	Distance int64 `json:"totalDistanceMeters"`
	Travel   int64 `json:"totalTravelTimeSeconds"`
}

var sharedColors = [...]string{"#3B82F6", "#10B981", "#F59E0B", "#EF4444", "#8B5CF6", "#EC4899", "#14B8A6", "#F97316", "#6366F1", "#84CC16"}

func (h *Handler) compare(ctx context.Context, viewer uuid.UUID, selected []uuid.UUID, from, to time.Time) (*comparison, error) {
	allowed, err := h.store.sharedProfiles(ctx, viewer)
	if err != nil {
		return nil, err
	}
	if len(selected) == 0 {
		for _, profile := range allowed {
			selected = append(selected, profile.UserID)
		}
	}
	profiles := make(map[uuid.UUID]sharedProfile, len(allowed))
	for _, profile := range allowed {
		profiles[profile.UserID] = profile
	}
	for _, id := range selected {
		if _, ok := profiles[id]; !ok {
			return nil, problem.Forbidden("ACCESS_DENIED", "Not authorized to view this timeline")
		}
	}
	out := &comparison{RequestingUserID: viewer, Start: from, End: to, Timelines: make([]sharedTimeline, 0, len(selected))}
	for i, id := range selected {
		t, err := h.store.read(ctx, id, from, to, false)
		if err != nil {
			return nil, err
		}
		item := sharedTimeline{
			sharedProfile: profiles[id], Color: sharedColors[i%len(sharedColors)], Timeline: t, Segments: [][]gps.PathPoint{},
			Stats: sharedStats{Stays: t.StaysCount, Trips: t.TripsCount, DataGaps: t.DataGapsCount},
		}
		for _, trip := range t.Trips {
			item.Stats.Distance += trip.DistanceMeters
			item.Stats.Travel += trip.TripDuration
		}
		path, err := h.paths.Path(ctx, id, from, to, false)
		if err != nil {
			return nil, err
		}
		if len(path.Points) > 0 {
			item.Segments = append(item.Segments, path.Points)
		}
		out.Timelines = append(out.Timelines, item)
	}
	out.GeneratedAt = time.Now().UTC()
	return out, nil
}
