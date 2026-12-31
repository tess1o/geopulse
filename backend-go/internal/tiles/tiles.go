// Package tiles checks the addresses of map servers that users enter.
package tiles

import (
	"net/url"
	"strings"
)

// IsRaster is for servers of images, whose address has {z}, {x} and {y}.
func IsRaster(text string) bool {
	return isMapURL(text) && strings.Contains(text, "{z}") && strings.Contains(text, "{x}") && strings.Contains(text, "{y}")
}

// IsStyle is for descriptions of vector maps.
func IsStyle(text string) bool {
	u, err := url.Parse(text)
	if err != nil || !isMapURL(text) || strings.Contains(text, "{z}") || strings.Contains(text, "{x}") || strings.Contains(text, "{y}") {
		return false
	}
	path := strings.ToLower(u.Path)
	return strings.HasSuffix(path, ".json") || strings.Contains(path, "/style")
}

func isMapURL(text string) bool {
	lower := strings.ToLower(text)
	for _, part := range []string{"javascript:", "data:", "file:", "ftp:", ".."} {
		if strings.Contains(lower, part) {
			return false
		}
	}
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}
