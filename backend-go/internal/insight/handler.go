package insight

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

func Routes(r *web.Router, s *Service) {
	r.User("GET /journey-insights", func(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
		insights, err := s.Of(r.Context(), userID)
		if err != nil {
			return err
		}
		return web.WriteJSON(w, insights)
	})
}
