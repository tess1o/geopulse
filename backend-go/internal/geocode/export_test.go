package geocode

import "time"

// AgePreviews lets time pass for the previews of addresses.
func AgePreviews(g *Geocoder, by time.Duration) {
	g.previews.Range(func(user, value any) bool {
		older := *value.(*pendingPreview)
		older.expires = older.expires.Add(-by)
		g.previews.Store(user, &older)
		return true
	})
}
