package geocode

import (
	"regexp"
	"strconv"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

//openapi:schema ReverseGeocodingUpdateDTO
type update struct {
	DisplayName string  `json:"displayName" example:"Central Railway Station"`
	City        *string `json:"city" example:"Kyiv"`
	Country     *string `json:"country" example:"Ukraine"`
}

func (q *update) Validate(c *problem.Check) {
	c.NotBlank("displayName", q.DisplayName, "Display name cannot be blank")
	c.MaxLength("displayName", q.DisplayName, 1000, "Display name must be less than 1000 characters")
	c.Length("city", q.City, 0, 200, "City must be less than 200 characters")
	c.Length("country", q.Country, 0, 100, "Country must be less than 100 characters")
}

//openapi:schema BulkUpdateGeocodingDto
type bulkUpdate struct {
	IDs           []int64 `json:"geocodingIds" example:"[301, 302]"`
	UpdateCity    bool    `json:"updateCity" example:"true"`
	City          string  `json:"city" example:"Kyiv"`
	UpdateCountry bool    `json:"updateCountry" example:"false"`
	Country       string  `json:"country" example:"Ukraine"`
}

func (q *bulkUpdate) Validate(c *problem.Check) {
	c.Given("geocodingIds", q.IDs != nil, "Geocoding IDs cannot be null")
	c.NotEmpty("geocodingIds", len(q.IDs), "Geocoding IDs cannot be empty")
	c.MaxLength("city", q.City, 200, "City must be less than 200 characters")
	c.MaxLength("country", q.Country, 100, "Country must be less than 100 characters")
	c.True("cityValid", !q.UpdateCity || strings.TrimSpace(q.City) != "", "City value is required when updateCity is true")
	c.True("countryValid", !q.UpdateCountry || strings.TrimSpace(q.Country) != "", "Country value is required when updateCountry is true")
	c.True("atLeastOneFieldSelected", q.UpdateCity || q.UpdateCountry, "At least one field must be selected for update")
}

//openapi:schema GeocodingCandidateRequest
type candidateRequest struct {
	Provider string `json:"providerName"`
}

func (q *candidateRequest) Validate(c *problem.Check) {
	c.NotBlank("providerName", q.Provider, "must not be blank")
	c.MaxLength("providerName", q.Provider, 100, "size must be between 0 and 100")
}

//openapi:schema GeocodingCandidateSelection
type selection struct {
	PreviewID   *uuid.UUID `json:"previewId"`
	CandidateID *int       `json:"candidateId"`
}

func (q *selection) Validate(c *problem.Check) {
	c.Given("previewId", q.PreviewID != nil, "must not be null")
	c.Given("candidateId", q.CandidateID != nil, "must not be null")
	c.Range("candidateId", q.CandidateID, 0, 9, "must be greater than or equal to 0", "must be less than or equal to 9")
}

//openapi:schema CreateNormalizationRuleRequest
type ruleRequest struct {
	RuleType      normalizationRuleType `json:"ruleType" example:"CITY"`
	SourceCountry *string               `json:"sourceCountry" example:"Ukraine"`
	SourceCity    *string               `json:"sourceCity" example:"Kiev"`
	TargetCountry *string               `json:"targetCountry" example:"Ukraine"`
	TargetCity    *string               `json:"targetCity" example:"Kyiv"`
}

func (q *ruleRequest) Validate(c *problem.Check) {
	c.Given("ruleType", q.RuleType != "", "Rule type is required")
	c.Length("sourceCity", q.SourceCity, 0, 200, "Source city must be less than 200 characters")
	c.Length("targetCity", q.TargetCity, 0, 200, "Target city must be less than 200 characters")
	c.Length("sourceCountry", q.SourceCountry, 0, 100, "Source country must be less than 100 characters")
	c.Length("targetCountry", q.TargetCountry, 0, 100, "Target country must be less than 100 characters")
	c.True("cityRuleValid", q.RuleType != "CITY" || strings.TrimSpace(text(q.SourceCity)) != "" && strings.TrimSpace(text(q.TargetCity)) != "", "City rule requires sourceCity and targetCity")
	c.True("countryRuleValid", q.RuleType != "COUNTRY" || strings.TrimSpace(text(q.SourceCountry)) != "" && strings.TrimSpace(text(q.TargetCountry)) != "", "Country rule requires sourceCountry and targetCountry")
}

//openapi:schema ApplyNormalizationRulesRequest
type applyRequest struct {
	Geocoding bool `json:"applyToGeocoding" example:"true"`
	Favorites bool `json:"applyToFavorites" example:"true"`
}

func (q *applyRequest) Validate(c *problem.Check) {
	c.True("scopeValid", q.Geocoding || q.Favorites, "At least one scope must be selected")
}

//openapi:schema ReverseGeocodingReconcileRequest
type reconcileRequest struct {
	Provider string  `json:"providerName" example:"Nominatim"`
	IDs      []int64 `json:"geocodingIds" example:"[301, 302]"`
	All      bool    `json:"reconcileAll" example:"false"`
	Filter   string  `json:"filterByProvider" example:"Photon"`
}

func (q *reconcileRequest) Validate(c *problem.Check) {
	c.NotBlank("providerName", q.Provider, "Provider name is required")
	c.Given("geocodingIds", q.IDs != nil, "Geocoding IDs list is required")
}

// providerRequest is a provider of an administrator. It is on unless the request says something else.
//
//openapi:schema CustomGeocodingProviderRequest
type providerRequest struct {
	Name        *string            `json:"name" example:"my-nominatim"`
	DisplayName string             `json:"displayName" example:"Self-hosted Nominatim"`
	Type        *string            `json:"type" example:"nominatim"`
	URL         string             `json:"url" example:"https://nominatim.example.com"`
	Enabled     web.Optional[bool] `json:"enabled" example:"true"`
	Language    *string            `json:"language" example:"en"`
	Headers     map[string]string  `json:"headers"`
	DelayMS     *int               `json:"delayMs" example:"1000"`
}

var (
	providerName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	providerType = regexp.MustCompile(`^(photon|nominatim)$`)
)

func (q *providerRequest) Validate(c *problem.Check) {
	for _, f := range []struct {
		name, value string
		most        int
	}{{"name", text(q.Name), 50}, {"displayName", q.DisplayName, 50}, {"type", text(q.Type), 0}, {"url", q.URL, 500}} {
		c.NotBlank(f.name, f.value, "must not be blank")
		if f.most > 0 {
			c.MaxLength(f.name, f.value, f.most, "size must be between 0 and "+strconv.Itoa(f.most))
		}
	}
	c.Pattern("name", q.Name, providerName, "Provider name must use lowercase letters, numbers, and hyphens")
	c.Pattern("type", q.Type, providerType, "Type must be photon or nominatim")
	if q.Language != nil {
		c.MaxLength("language", *q.Language, 50, "size must be between 0 and 50")
	}
}

func (q *providerRequest) definition() Definition {
	enabled := !q.Enabled.Given
	if q.Enabled.Value != nil {
		enabled = *q.Enabled.Value
	}
	return Definition{text(q.Name), q.DisplayName, text(q.Type), q.URL, enabled, q.Language, q.Headers, q.DelayMS}
}

//openapi:schema UpdateNormalizationRuleRequest
type updateRuleRequest ruleRequest

func (q *updateRuleRequest) Validate(c *problem.Check) { (*ruleRequest)(q).Validate(c) }

//openapi:schema NormalizationRuleType
type normalizationRuleType string

const (
	countryRule normalizationRuleType = "COUNTRY"
	cityRule    normalizationRuleType = "CITY"
)
