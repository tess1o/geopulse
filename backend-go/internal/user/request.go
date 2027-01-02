package user

import (
	"encoding/json/v2"
	"regexp"
	"slices"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

//openapi:schema UserRegistrationRequest
type Registration struct {
	Email    string  `json:"email" example:"jane@example.com"`
	Password *string `json:"password" example:"correct-horse-battery"`
	FullName *string `json:"fullName" example:"Jane Doe"`
	Timezone *string `json:"timezone" example:"Europe/Kyiv"`
	Language *string `json:"language" example:"en" openapi:"maxLength=16"`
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

//openapi:schema UpdateProfileRequest
type profileRequest struct {
	FullName      *string    `json:"fullName" example:"Jane Doe"`
	Avatar        *string    `json:"avatar" example:"/avatars/avatar3.png"`
	Timezone      *string    `json:"timezone" example:"Europe/Kyiv"`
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

//openapi:schema UserUiPreferences
type uiRequest struct {
	DistanceUnit       *distanceUnit    `json:"distanceUnit,omitzero" example:"KILOMETERS"`
	TemperatureUnit    *temperatureUnit `json:"temperatureUnit,omitzero" example:"CELSIUS"`
	DateFormat         *string          `json:"dateFormat,omitzero" example:"DMY"`
	TimeFormat         *string          `json:"timeFormat,omitzero" example:"24h"`
	Language           *string          `json:"language,omitzero" example:"en" openapi:"maxLength=16"`
	TimeDisplayMode    *string          `json:"timeDisplayMode,omitzero" example:"profile"`
	DefaultRedirectURL *string          `json:"defaultRedirectUrl,omitzero" example:"/app/timeline"`
}

//openapi:schema DistanceUnit
type distanceUnit string

const (
	distanceUnitKilometers distanceUnit = "KILOMETERS"
	distanceUnitMiles      distanceUnit = "MILES"
)

//openapi:schema TemperatureUnit
type temperatureUnit string

const (
	temperatureUnitCelsius    temperatureUnit = "CELSIUS"
	temperatureUnitFahrenheit temperatureUnit = "FAHRENHEIT"
)

//openapi:schema MapRenderMode
type renderMode string

const (
	renderModeRaster renderMode = "RASTER"
	renderModeVector renderMode = "VECTOR"
)

//openapi:schema MapColorScheme
type colorScheme string

const (
	colorSchemeDefault        colorScheme = "DEFAULT"
	colorSchemeRedGreenSafe   colorScheme = "RED_GREEN_SAFE"
	colorSchemeBlueYellowSafe colorScheme = "BLUE_YELLOW_SAFE"
	colorSchemeHighContrast   colorScheme = "HIGH_CONTRAST"
)

//openapi:schema PathColorMode
type pathColorMode string

const (
	pathColorModeSingle pathColorMode = "SINGLE"
	pathColorModeDay    pathColorMode = "DAY"
)

//openapi:schema TripType
type movement string

const (
	movementWalk            movement = "WALK"
	movementBicycle         movement = "BICYCLE"
	movementRunning         movement = "RUNNING"
	movementCar             movement = "CAR"
	movementMotorcycle      movement = "MOTORCYCLE"
	movementPublicTransport movement = "PUBLIC_TRANSPORT"
	movementTrain           movement = "TRAIN"
	movementFlight          movement = "FLIGHT"
	movementBoat            movement = "BOAT"
	movementUnknown         movement = "UNKNOWN"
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

//openapi:schema TimelineDisplayPreferences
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

//openapi:schema UpdateUserPasswordRequest
type passwordRequest struct {
	OldPassword string `json:"oldPassword" example:"correct-horse-battery"`
	NewPassword string `json:"newPassword" example:"new-long-passphrase"`
}

func (q *passwordRequest) Validate(c *problem.Check) {
	c.NotBlank("newPassword", q.NewPassword, "New password is required")
}

//openapi:schema DeleteAccountRequest
type deletionRequest struct {
	// The current password. Required when the account has one.
	Password string `json:"password" example:"correct-horse-battery"`
	// The account's email address. Required when the account has no password (single sign-on).
	Email string `json:"email" example:"me@example.com"`
}

//openapi:schema Role
type role string

const (
	roleUser  role = "USER"
	roleAdmin role = "ADMIN"
)

func (v *role) UnmarshalText(text []byte) error { return web.OneOf(v, text, plain, administrator) }

//openapi:schema UpdateUserRoleRequest
type roleRequest struct {
	Role role `json:"role" example:"ADMIN"`
}

func (r *roleRequest) Validate(c *problem.Check) { c.Given("role", r.Role != "", "must not be null") }
