package web

import (
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// In demo mode everybody can sign in as a demo user. These users, and people who are not signed in, may look at everything
// but not change anything, and not download all data at once. Administrators may do what they always may.

// allowedWrites are requests of demo users that only look like changes.
var allowedWrites = []string{"POST /timeline/search", "POST /mcp"}

var blockedPublic = []string{"POST /registrations", "POST /registration-invitations/{token}/registrations"}

var downloads = regexp.MustCompile(`^GET /(exports(/.*)?|gps/points/exports|(location-analytics|places)/.+/visits/export)$`)

func blockedForDemoUsers(route string) bool {
	return blockedInDemo(route) || !strings.HasPrefix(route, "GET ") && !slices.Contains(allowedWrites, route)
}

// blockedInDemo is for endpoints anyone can call.
func blockedInDemo(route string) bool {
	return slices.Contains(blockedPublic, route) || strings.HasPrefix(route, "POST /gps/ingest/") || downloads.MatchString(route)
}

func errDemo(w http.ResponseWriter) error {
	w.Header().Set("X-GeoPulse-Demo-Blocked", "true")
	return problem.Forbidden("ACCESS_DENIED", "This action is disabled in demo mode.")
}
