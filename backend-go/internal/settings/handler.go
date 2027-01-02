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
	h, api := handler{s}, r.API("Admin: System Settings")
	api.AdminView("GET /admin/settings", "AdminSettingsResource_getAllSettings", h.all)
	api.AdminView("GET /admin/settings/categories/{category}", "AdminSettingsResource_getSettingsByCategory", h.category)
	api.Admin("PUT /admin/settings/keys/{key}", "AdminSettingsResource_updateSetting", h.update)
	api.Admin("DELETE /admin/settings/keys/{key}", "AdminSettingsResource_resetSetting", h.reset)
	api.Admin("POST /admin/settings/bulk", "AdminSettingsResource_bulkUpdateSettings", h.updateAll)
}

type categorizedSettings map[string][]Info

// List all settings
//
// Returns all server-wide settings grouped by category. Each setting has its current value, type, description, default value, and whether it still uses
// the default from the environment configuration.
func (h handler) all(r *http.Request, _ uuid.UUID, _ web.None) (categorizedSettings, error) {
	all := categorizedSettings{}
	for _, name := range Categories {
		list, err := h.Category(r.Context(), name)
		if err != nil {
			return nil, err
		}
		all[name] = list
	}
	return all, nil
}

type categoryPath struct{ Category string }

func (q *categoryPath) Read(p *web.Parameters) {
	p.Path("category", &q.Category, "Settings category: `auth`, `geocoding`, `weather`, `poi`, `map-matching`, `panoramax`, `ai`, `gps`, `import`, `export`, or `system`.", "geocoding")
}

// List settings in a category
//
// Returns the server-wide settings of one category.
func (h handler) category(r *http.Request, _ uuid.UUID, q categoryPath) ([]Info, error) {
	return h.Category(r.Context(), q.Category)
}

type settingPath struct{ Key string }

func (q *settingPath) Read(p *web.Parameters) {
	p.Path("key", &q.Key, "Setting key, as returned by `GET /api/v1/admin/settings`.", "auth.registration.enabled")
}

//openapi:schema UpdateSettingRequest
type valueRequest struct {
	Key   string  `json:"key" example:"auth.registration.enabled"`
	Value *string `json:"value" example:"false"`
}

type settingUpdate struct {
	settingPath
	Body valueRequest
}

func (q *settingUpdate) Read(p *web.Parameters) {
	q.settingPath.Read(p)
	p.BodyWith(&q.Body, func(w http.ResponseWriter, r *http.Request) error {
		// The key comes from the path. Ignore any key in the body.
		var body singleValue
		if err := web.ReadJSON(w, r, &body); err != nil {
			return err
		}
		q.Body.Value = body.Value
		return nil
	})
}

type singleValue struct {
	Value *string `json:"value"`
}

func (v *singleValue) Validate(c *problem.Check) {
	c.Given("value", v.Value != nil, "must not be null")
}

// Update a setting
//
// Saves a new value for one setting in the database, overriding the environment default. The value is validated against the setting type, and the change
// is recorded in the audit log (secrets are redacted). Use the bulk endpoint for geocoding and weather settings, which depend on each other.
func (h handler) update(r *http.Request, userID uuid.UUID, q settingUpdate) (web.None, error) {
	return web.None{}, changeError(h.Change(r.Context(), By{userID, web.ClientIP(r)}, Change{q.Key, *q.Body.Value}))
}

func changeError(err error) error {
	if why, ok := Invalid(err); ok {
		return problem.BadRequest("INVALID_ADMIN_SETTINGS", why)
	}
	return err
}

//openapi:schema SettingResetResponse
type defaultResponse struct {
	Value string `json:"defaultValue"`
}

// Reset a setting
//
// Deletes the saved value of a setting so the default from the environment configuration applies again, and returns that default.
func (h handler) reset(r *http.Request, userID uuid.UUID, q settingPath) (defaultResponse, error) {
	value, err := h.ResetFor(r.Context(), By{userID, web.ClientIP(r)}, q.Key)
	return defaultResponse{value}, err
}

//openapi:schema BulkUpdateRequest
type changesRequest struct {
	Settings []valueRequest `json:"settings"`
}

type validatedChanges changesRequest

func (q *validatedChanges) Validate(c *problem.Check) {
	c.Given("settings", q.Settings != nil, "must not be null")
	seen := map[string]bool{}
	for i, s := range q.Settings {
		c.Given(fmt.Sprintf("settings[%d].value", i), s.Value != nil, "must not be null")
		c.True(fmt.Sprintf("settings[%d].key", i), !seen[s.Key], "must not be there twice")
		seen[s.Key] = true
	}
}

type bulkUpdate struct{ Body changesRequest }

func (q *bulkUpdate) Read(p *web.Parameters) {
	p.BodyWith(&q.Body, func(w http.ResponseWriter, r *http.Request) error {
		return web.ReadJSON(w, r, (*validatedChanges)(&q.Body))
	})
}

// Update several settings
//
// Saves several settings in one transaction. Geocoding and weather changes are validated together (for example, enabling a provider together with its
// API key); if any value is invalid, nothing is saved.
//
//openapi:answer Settings saved
func (h handler) updateAll(r *http.Request, userID uuid.UUID, q bulkUpdate) (web.None, error) {
	changes := make([]Change, len(q.Body.Settings))
	for i, s := range q.Body.Settings {
		changes[i] = Change{s.Key, *s.Value}
	}
	return web.None{}, changeError(h.ChangeTogether(r.Context(), By{userID, web.ClientIP(r)}, changes))
}
