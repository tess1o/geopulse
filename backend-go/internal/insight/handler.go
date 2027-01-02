package insight

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, s *Service) {
	api := r.API("Journey Insights")
	h := handler{s}
	api.User("GET /journey-insights", "JourneyInsightResource_getJourneyInsights", h.insights)
}

// Get journey insights
//
// Returns long-term insights computed from all of the signed-in user's data: geography (countries and cities), time patterns, distance traveled,
// weather, and achievements.
func (h handler) insights(r *http.Request, userID uuid.UUID, _ web.None) (*Insights, error) {
	return h.Of(r.Context(), userID)
}
