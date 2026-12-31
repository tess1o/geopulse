package settings

import (
	"fmt"
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Store }

func Routes(r *web.Router, s *Store) {
	h := handler{s}
	r.AdminView("GET /admin/settings", h.all)
	r.AdminView("GET /admin/settings/categories/{category}", h.category)
	r.Admin("PUT /admin/settings/keys/{key}", h.update)
	r.Admin("DELETE /admin/settings/keys/{key}", h.reset)
	r.Admin("POST /admin/settings/bulk", h.updateAll)
}

func (h handler) all(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	all := map[string][]Info{}
	for _, name := range Categories {
		list, err := h.Category(r.Context(), name)
		if err != nil {
			return err
		}
		all[name] = list
	}
	return web.WriteJSON(w, all)
}

func (h handler) category(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	list, err := h.Category(r.Context(), r.PathValue("category"))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, list)
}

type valueRequest struct {
	Value *string `json:"value"`
}

func (v *valueRequest) Validate(c *problem.Check) {
	c.Given("value", v.Value != nil, "must not be null")
}

func (h handler) update(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body valueRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	return done(w, h.Change(r.Context(), By{userID, web.ClientIP(r)}, Change{r.PathValue("key"), *body.Value}))
}

func done(w http.ResponseWriter, err error) error {
	if why, ok := Invalid(err); ok {
		return problem.BadRequest("INVALID_ADMIN_SETTINGS", why)
	}
	if err != nil {
		return err
	}
	return web.NoContent(w)
}

func (h handler) reset(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	value, err := h.ResetFor(r.Context(), By{userID, web.ClientIP(r)}, r.PathValue("key"))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, map[string]string{"defaultValue": value})
}

type changesRequest struct {
	Settings []struct {
		Key   string  `json:"key"`
		Value *string `json:"value"`
	} `json:"settings"`
}

func (q *changesRequest) Validate(c *problem.Check) {
	c.Given("settings", q.Settings != nil, "must not be null")
	seen := map[string]bool{}
	for i, s := range q.Settings {
		c.Given(fmt.Sprintf("settings[%d].value", i), s.Value != nil, "must not be null")
		c.True(fmt.Sprintf("settings[%d].key", i), !seen[s.Key], "must not be there twice")
		seen[s.Key] = true
	}
}

func (h handler) updateAll(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body changesRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	changes := make([]Change, len(body.Settings))
	for i, s := range body.Settings {
		changes[i] = Change{s.Key, *s.Value}
	}
	return done(w, h.ChangeTogether(r.Context(), By{userID, web.ClientIP(r)}, changes))
}
