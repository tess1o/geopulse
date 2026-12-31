package web

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// preflight tells browsers that pages of other sites may call the API, if they are configured. It returns true when the
// request was only the question of the browser and is answered.
func (router *Router) preflight(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if len(router.cfg.CORS) == 0 || origin == "" || !slices.ContainsFunc(router.cfg.CORS, func(allowed string) bool { return allows(allowed, origin) }) {
		return false
	}
	h := w.Header()
	h.Add("Vary", "Origin")
	h.Set("Access-Control-Allow-Origin", origin)
	h.Set("Access-Control-Allow-Credentials", "true")
	h.Set("Access-Control-Expose-Headers", "Location,Content-Disposition")
	if r.Method != http.MethodOptions || r.Header.Get("Access-Control-Request-Method") == "" {
		return false
	}
	h.Set("Access-Control-Allow-Methods", "GET,POST,PUT,PATCH,DELETE,OPTIONS")
	h.Set("Access-Control-Allow-Headers", "Content-Type,Authorization,Accept,X-CSRF-Token")
	w.WriteHeader(http.StatusOK)
	return true
}

// allows compares an origin with a configured one: *, an address, or a regular expression between slashes.
func allows(configured, origin string) bool {
	if expression, ok := strings.CutPrefix(configured, "/"); ok {
		matched, err := regexp.MatchString("^(?:"+strings.TrimSuffix(expression, "/")+")$", origin)
		return matched && err == nil
	}
	return configured == "*" || strings.EqualFold(configured, origin)
}
