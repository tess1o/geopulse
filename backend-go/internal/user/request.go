package user

import (
	"encoding/json/v2"
	"regexp"
	"slices"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

// Registration is what a new user enters.
type Registration struct {
	Email    string  `json:"email"`
	Password *string `json:"password"`
	FullName *string `json:"fullName"`
	Timezone *string `json:"timezone"`
	Language *string `json:"language"`
}

func (q *Registration) Validate(c *problem.Check) {
	c.NotBlank("email", q.Email, "Email is required")
	c.Email("email", q.Email, "Invalid email format")
	c.MaxLength("email", q.Email, 254, "Email cannot exceed 254 characters")
	c.NotBlank("password", text(q.Password), "Password is required")
	c.Length("password", q.Password, 3, 128, "Password must be between 3 and 128 characters")
	c.Length("fullName", q.FullName, 1, 100, "Full name must be between 1 and 100 characters")
	c.Length("timezone", q.Timezone, 0, 255, "Timezone cannot exceed 255 characters")
	checkLanguage(c, "language", q.Language)
}

// New returns the account to be created.
func (q *Registration) New() New {
	return New{Email: q.Email, Password: text(q.Password), FullName: q.FullName, Timezone: text(q.Timezone), Language: text(q.Language)}
}

func text(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func checkLanguage(c *problem.Check, field string, name *string) {
	if name != nil && !slices.Contains(languages, *name) {
		c.Invalid(field, "INVALID_VALUE", "Language must be one of: "+strings.Join(languages, ", "))
	}
}

type profileRequest struct {
	FullName      *string    `json:"fullName"`
	Avatar        *string    `json:"avatar"`
	Timezone      *string    `json:"timezone"`
	UIPreferences *uiRequest `json:"uiPreferences"`
}

func (q *profileRequest) Validate(c *problem.Check) {
	c.Length("fullName", q.FullName, 1, 100, "Full name must be between 1 and 100 characters")
	c.Length("avatar", q.Avatar, 0, 500, "Avatar URL cannot exceed 500 characters")
	c.Length("timezone", q.Timezone, 0, 255, "Timezone cannot exceed 255 characters")
	if q.UIPreferences != nil {
		c.In("uiPreferences", q.UIPreferences.Validate)
	}
}

type uiRequest struct {
	DistanceUnit       *distanceUnit    `json:"distanceUnit,omitzero"`
	TemperatureUnit    *temperatureUnit `json:"temperatureUnit,omitzero"`
	DateFormat         *string          `json:"dateFormat,omitzero"`
	TimeFormat         *string          `json:"timeFormat,omitzero"`
	Language           *string          `json:"language,omitzero"`
	TimeDisplayMode    *string          `json:"timeDisplayMode,omitzero"`
	DefaultRedirectURL *string          `json:"defaultRedirectUrl,omitzero"`
}

type (
	distanceUnit    string
	temperatureUnit string
	renderMode      string
	colorScheme     string
	pathColorMode   string
	movement        string
)

func (u *distanceUnit) UnmarshalText(text []byte) error {
	return web.OneOf(u, text, "KILOMETERS", "MILES")
}

func (u *temperatureUnit) UnmarshalText(text []byte) error {
	return web.OneOf(u, text, "CELSIUS", "FAHRENHEIT")
}

func (m *renderMode) UnmarshalText(text []byte) error {
	return web.OneOf(m, text, "RASTER", "VECTOR")
}

func (s *colorScheme) UnmarshalText(text []byte) error {
	return web.OneOf(s, text, "DEFAULT", "RED_GREEN_SAFE", "BLUE_YELLOW_SAFE", "HIGH_CONTRAST")
}

func (m *pathColorMode) UnmarshalText(text []byte) error {
	return web.OneOf(m, text, "SINGLE", "DAY")
}

func (m *movement) UnmarshalText(text []byte) error {
	return web.OneOf(m, text, "WALK", "RUNNING", "BICYCLE", "CAR", "MOTORCYCLE", "PUBLIC_TRANSPORT", "TRAIN", "FLIGHT", "BOAT", "UNKNOWN")
}

var (
	dateFormat   = regexp.MustCompile(`^(MDY|DMY|DMY_DOT|YMD)$`)
	timeFormat   = regexp.MustCompile(`^(24h|12h)$`)
	timeDisplay  = regexp.MustCompile(`^(profile|location)$`)
	datePreset   = regexp.MustCompile(`^(today|yesterday|lastWeek|lastMonth)?$`)
	color        = regexp.MustCompile(`^(#[0-9A-Fa-f]{6})?$`)
	speedPalette = regexp.MustCompile(`^(DEFAULT|RED_GREEN_SAFE|BLUE_YELLOW_SAFE|HIGH_CONTRAST|OFF)?$`)
	heatmap      = regexp.MustCompile(`^(CLASSIC|VIRIDIS|CIVIDIS)?$`)
	dayPalette   = regexp.MustCompile(`^(CLASSIC|OKABE_ITO|TOL_MUTED|CONTRAST)?$`)
)

func (q *uiRequest) Validate(c *problem.Check) {
	c.Pattern("dateFormat", q.DateFormat, dateFormat, "Date format must be one of: MDY, DMY, DMY_DOT, YMD")
	c.Pattern("timeFormat", q.TimeFormat, timeFormat, "Time format must be one of: 24h, 12h")
	checkLanguage(c, "language", q.Language)
	c.Pattern("timeDisplayMode", q.TimeDisplayMode, timeDisplay, "Time display mode must be one of: profile, location")
	c.Length("defaultRedirectUrl", q.DefaultRedirectURL, 0, 1000, "Default redirect URL cannot exceed 1000 characters")
}

type displayRequest struct {
	CustomMapTileURL                 *string        `json:"customMapTileUrl,omitzero"`
	CustomMapStyleURL                *string        `json:"customMapStyleUrl,omitzero"`
	MapRenderMode                    *renderMode    `json:"mapRenderMode,omitzero"`
	PathSimplificationEnabled        *bool          `json:"pathSimplificationEnabled,omitzero"`
	PathSimplificationTolerance      *float64       `json:"pathSimplificationTolerance,omitzero"`
	PathMaxPoints                    *int           `json:"pathMaxPoints,omitzero"`
	PathAdaptiveSimplification       *bool          `json:"pathAdaptiveSimplification,omitzero"`
	DefaultDateRangePreset           *string        `json:"defaultDateRangePreset,omitzero"`
	ShowCurrentLocationTelemetry     *bool          `json:"showCurrentLocationTelemetry,omitzero"`
	ShowUnknownActivity              *bool          `json:"showUnknownActivity,omitzero"`
	Enable3dBuildingsByDefault       *bool          `json:"enable3dBuildingsByDefault,omitzero"`
	MapMatchingEnabled               *bool          `json:"mapMatchingEnabled,omitzero"`
	MapMatchingExcludedMovementTypes []movement     `json:"mapMatchingExcludedMovementTypes,omitzero"`
	DefaultPathColor                 *string        `json:"defaultPathColor,omitzero"`
	ActivePathColor                  *string        `json:"activePathColor,omitzero"`
	ColorScheme                      *colorScheme   `json:"colorScheme,omitzero"`
	SpeedBandPalette                 *string        `json:"speedBandPalette,omitzero"`
	HeatmapGradient                  *string        `json:"heatmapGradient,omitzero"`
	PathColorMode                    *pathColorMode `json:"pathColorMode,omitzero"`
	DayPalette                       *string        `json:"dayPalette,omitzero"`
	PathOutlineEnabled               *bool          `json:"pathOutlineEnabled,omitzero"`
	PathWidth                        *int           `json:"pathWidth,omitzero"`
	ShowMapScale                     *bool          `json:"showMapScale,omitzero"`
}

func (q *displayRequest) Validate(c *problem.Check) {
	c.Length("customMapTileUrl", q.CustomMapTileURL, 0, 1000, "Custom map tile URL cannot exceed 1000 characters")
	c.Length("customMapStyleUrl", q.CustomMapStyleURL, 0, 1000, "Custom map style URL cannot exceed 1000 characters")
	c.BetweenWith("pathSimplificationTolerance", q.PathSimplificationTolerance, 1, 100,
		"Path simplification tolerance must be at least 1.0 meters", "Path simplification tolerance cannot exceed 100.0 meters")
	c.Range("pathMaxPoints", q.PathMaxPoints, 0, 1000, "Path max points must be at least 0", "Path max points cannot exceed 1000")
	c.Pattern("defaultDateRangePreset", q.DefaultDateRangePreset, datePreset, "Default date range preset must be one of: today, yesterday, lastWeek, lastMonth")
	c.Pattern("defaultPathColor", q.DefaultPathColor, color, "Default path color must be a hex color like #007bff, or empty to reset to default")
	c.Pattern("activePathColor", q.ActivePathColor, color, "Active path color must be a hex color like #ef4444, or empty to reset to default")
	c.Pattern("speedBandPalette", q.SpeedBandPalette, speedPalette, "Speed band palette must be one of: DEFAULT, RED_GREEN_SAFE, BLUE_YELLOW_SAFE, HIGH_CONTRAST, OFF")
	c.Pattern("heatmapGradient", q.HeatmapGradient, heatmap, "Heatmap gradient must be one of: CLASSIC, VIRIDIS, CIVIDIS")
	c.Pattern("dayPalette", q.DayPalette, dayPalette, "Day palette must be one of: CLASSIC, OKABE_ITO, TOL_MUTED, CONTRAST")
	c.Range("pathWidth", q.PathWidth, 2, 10, "Path width must be at least 2 pixels", "Path width cannot exceed 10 pixels")
}

// changes returns the fields a request has, by name.
func changes(request any) (map[string]any, error) {
	text, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	var fields map[string]any
	return fields, json.Unmarshal(text, &fields)
}

type passwordRequest struct {
	OldPassword string `json:"oldPassword"`
	NewPassword string `json:"newPassword"`
}

func (q *passwordRequest) Validate(c *problem.Check) {
	c.NotBlank("newPassword", q.NewPassword, "New password is required")
}

type deletionRequest struct {
	Password string `json:"password"`
	Email    string `json:"email"`
}

type role string

func (v *role) UnmarshalText(text []byte) error { return web.OneOf(v, text, plain, administrator) }

type roleRequest struct {
	Role role `json:"role"`
}

func (r *roleRequest) Validate(c *problem.Check) { c.Given("role", r.Role != "", "must not be null") }
