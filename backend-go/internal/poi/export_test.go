package poi

import "net/http"

// LoadPhotosFrom lets a test have a server of its own for the photos.
func (s *Service) LoadPhotosFrom(host string, transport http.RoundTripper) {
	s.hosts, s.loader.Transport = []string{host}, transport
}
