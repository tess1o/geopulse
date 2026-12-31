package export

import (
	"context"
	"slices"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// part is one file of the native format.
type part struct {
	dataType string // how clients call it
	file     string
	name     string // in the file
	period   bool   // the file says from when to when it is
	step     string // of the progress
	text     string
	lists    []list
}

// list is a field of a file with many objects.
type list struct{ field, sql string }

const during = ` BETWEEN @from AND @to `

const gapDuring = `(start_time BETWEEN @from AND @to OR end_time BETWEEN @from AND @to OR start_time <= @from AND end_time >= @to)`

var (
	stayObject = jsonObject("id s.id", utc("timestamp", "s.timestamp"), end("s.timestamp", "s.stay_duration"), "latitude st_y(s.location)", "longitude st_x(s.location)",
		"duration s.stay_duration", "address s.location_name", "visitName s.visit_name", "favoriteId s.favorite_id", "geocodingId s.geocoding_id", "explanation s.explanation")
	tripObject = jsonObject("id t.id", utc("timestamp", "t.timestamp"), end("t.timestamp", "t.trip_duration"), "startLatitude st_y(t.start_point)", "startLongitude st_x(t.start_point)",
		"endLatitude st_y(t.end_point)", "endLongitude st_x(t.end_point)", "distance t.distance_meters", "duration t.trip_duration", "transportMode t.movement_type",
		"movementTypeSource t.movement_type_source", "avgGpsSpeed t.avg_gps_speed", "maxGpsSpeed t.max_gps_speed", "speedVariance t.speed_variance",
		"lowAccuracyPointsCount t.low_accuracy_points_count", "waterDistanceMeters t.water_distance_meters", "waterDistanceRatio t.water_distance_ratio",
		"longestWaterSegmentMeters t.longest_water_segment_meters", "waterSampleCount t.water_sample_count", "waterEvidenceAvailable t.water_evidence_available",
		"altitudeSustainedHeightMeters t.altitude_sustained_height_meters", "altitudeVerticalSpeedP90 t.altitude_vertical_speed_p90", "altitudeSampleCount t.altitude_sample_count",
		"explanation t.explanation")
	gapObject = jsonObject("id id", utc("startTime", "start_time"), utc("endTime", "end_time"), "durationSeconds duration_seconds", utc("createdAt", "created_at"), "explanation explanation")

	pointObject = jsonObject("id id", utc("timestamp", "timestamp"), "latitude st_y(coordinates)", "longitude st_x(coordinates)", "accuracy accuracy", "altitude altitude", "speed velocity",
		"source coalesce(source_type,'UNKNOWN')", "deviceId device_id", "battery battery")

	telemetryObject = jsonObject("id id", utc("timestamp", "timestamp"), "telemetry telemetry")

	favoriteFields = []string{"id id", "name name", "city city", "country country"}
	validity       = []string{utc("validFrom", "valid_from"), utc("validUntil", "valid_until"), "historyId history_id"}
	favoritePoints = `SELECT ` + jsonObject(slices.Concat(favoriteFields, []string{"latitude st_y(geometry)", "longitude st_x(geometry)"}, validity)...) + `
		FROM favorite_locations WHERE user_id = @user AND type = 'POINT' ORDER BY id`
	favoriteAreas = `SELECT ` + jsonObject(slices.Concat(favoriteFields, []string{"geometry st_asgeojson(geometry,15)::json", "northEastLatitude st_ymax(geometry)", "northEastLongitude st_xmax(geometry)",
		"southWestLatitude st_ymin(geometry)", "southWestLongitude st_xmin(geometry)"}, validity)...) + ` FROM favorite_locations WHERE user_id = @user AND type = 'AREA' ORDER BY id`

	addressObject = jsonObject("id g.id", "requestLatitude st_y(g.request_coordinates)", "requestLongitude st_x(g.request_coordinates)", "resultLatitude st_y(g.result_coordinates)",
		"resultLongitude st_x(g.result_coordinates)", "displayName g.display_name", "nameEdited g.name_edited", "providerName g.provider_name", utc("createdAt", "g.created_at"), utc("lastAccessedAt", "g.last_accessed_at"),
		"city g.city", "country g.country", "boundingBoxNorthEastLatitude st_ymax(g.bounding_box)", "boundingBoxNorthEastLongitude st_xmax(g.bounding_box)",
		"boundingBoxSouthWestLatitude st_ymin(g.bounding_box)", "boundingBoxSouthWestLongitude st_xmin(g.bounding_box)")

	editObject = jsonObject("id id", "groupId group_id", "seq seq", "kind kind", "payloadVersion payload_version", utc("anchorStart", "anchor_start"), utc("anchorEnd", "anchor_end"),
		utc("affectedFrom", "affected_from"), utc("affectedTo", "affected_to"), "payload payload", "beforeValues before_values", "favoriteId place_favorite_id", "geocodingId place_geocoding_id",
		"latitude place_latitude", "longitude place_longitude", "placeName place_name", "status status", "supersededById superseded_by", utc("createdAt", "created_at"), utc("updatedAt", "updated_at"))

	labelObject = jsonObject("id id", "name name", utc("startTime", "start_time"), utc("endTime", "end_time"), "source source", "isActive is_active", "color color", "showAsPreset show_as_preset",
		utc("createdAt", "created_at"), utc("updatedAt", "updated_at"))

	planObject = `json_build_object('id', i.id, 'title', i.title, 'notes', i.notes, 'latitude', i.latitude, 'longitude', i.longitude, 'plannedDay', i.planned_day, 'priority', i.priority,
		'travelMode', i.travel_mode, 'orderIndex', i.order_index, 'visited', i.is_visited, 'visitConfidence', i.visit_confidence, 'visitSource', i.visit_source, ` + pairs(utc("visitedAt", "i.visited_at")) + `,
		'manualOverrideState', i.manual_override_state, ` + pairs(utc("createdAt", "i.created_at")) + `, ` + pairs(utc("updatedAt", "i.updated_at")) + `)`
	workspaceObject = jsonObject("id t.id", "timelineLabelId t.timeline_label_id", "name t.name", utc("startTime", "t.start_time"), utc("endTime", "t.end_time"), "status t.status", "color t.color",
		"notes t.notes", utc("createdAt", "t.created_at"), utc("updatedAt", "t.updated_at"),
		"planItems coalesce((SELECT json_agg("+planObject+" ORDER BY i.order_index, i.created_at) FROM trip_plan_items i WHERE i.trip_id = t.id), '[]')",
		"collaborators coalesce((SELECT json_agg(json_build_object('userId', u.id, 'email', u.email, 'accessRole', c.access_role, "+pairs(utc("createdAt", "c.created_at"))+
			") ORDER BY c.created_at) FROM trip_collaborators c JOIN users u ON u.id = c.collaborator_user_id WHERE c.trip_id = t.id), '[]')")

	templateObject = jsonObject("id id", "name name", "destination destination", "externalRoutingMode external_routing_mode", "appriseConfigKey apprise_config_key", "appriseTag apprise_tag",
		"titleTemplate title_template", "bodyTemplate body_template", "defaultForEnter default_for_enter", "defaultForLeave default_for_leave", "enabled enabled", "sendInApp send_in_app",
		utc("createdAt", "created_at"), utc("updatedAt", "updated_at"))

	ruleObject = jsonObject("id r.id", "name r.name", "northEastLat r.north_east_lat", "northEastLon r.north_east_lon", "southWestLat r.south_west_lat", "southWestLon r.south_west_lon",
		"monitorEnter r.monitor_enter", "monitorLeave r.monitor_leave", "cooldownSeconds r.cooldown_seconds", "enterTemplateId r.enter_template_id", "leaveTemplateId r.leave_template_id",
		"status r.status", "subjects coalesce((SELECT json_agg(json_build_object('userId', u.id, 'email', u.email, "+pairs(utc("createdAt", "s.created_at"))+
			")) FROM geofence_rule_subjects s JOIN users u ON u.id = s.subject_user_id WHERE s.rule_id = r.id), '[]')", utc("createdAt", "r.created_at"), utc("updatedAt", "r.updated_at"))

	noteObject = jsonObject("id id", "title title", "contentMarkdown content_markdown", "snippet snippet", utc("eventTime", "event_time"), "latitude st_y(location)", "longitude st_x(location)",
		"locationSource location_source", "anchorType anchor_type", "stayId stay_id", "tripId trip_id", utc("sourceItemStartTime", "source_item_start_time"),
		"sourceItemDurationSeconds source_item_duration_seconds", "sourceStartLatitude source_start_latitude", "sourceStartLongitude source_start_longitude",
		"sourceEndLatitude source_end_latitude", "sourceEndLongitude source_end_longitude", "sourceDistanceMeters source_distance_meters", utc("createdAt", "created_at"),
		utc("updatedAt", "updated_at"), utc("deletedAt", "deleted_at"))

	sampleObject = jsonObject("id id", "provider provider", "source source", "requestedLatitude requested_latitude", "requestedLongitude requested_longitude", "providerLatitude provider_latitude",
		"providerLongitude provider_longitude", "latitudeBucket latitude_bucket", "longitudeBucket longitude_bucket", utc("observedAt", "observed_at"), utc("fetchedAt", "fetched_at"),
		"timezone timezone", "weatherCode weather_code", "temperature temperature", "apparentTemperature apparent_temperature", "humidity humidity", "precipitation precipitation", "rain rain",
		"snowfall snowfall", "cloudCover cloud_cover", "windSpeed wind_speed", "windGust wind_gust", "windDirection wind_direction", "pressure pressure", "rawData raw_data",
		utc("createdAt", "created_at"), utc("updatedAt", "updated_at"))

	wayObject = jsonObject("id m.id", "tripId m.trip_id", utc("tripTimestamp", "t.timestamp"), "provider m.provider", "profile m.profile", "configHash m.config_hash", "inputHash m.input_hash",
		"status m.status", "attempts m.attempts", utc("nextAttemptAt", "m.next_attempt_at"), utc("lastAttemptAt", "m.last_attempt_at"), utc("completedAt", "m.completed_at"),
		"matchedSegmentsJson m.matched_segments_json", "source m.source", "priority m.priority", utc("createdAt", "m.created_at"), utc("updatedAt", "m.updated_at"))
)

// pairs turns "name expression" into what json_build_object needs.
func pairs(field string) string {
	text := jsonObject(field)
	return text[len("json_build_object(") : len(text)-len(")::text")]
}

const (
	stays    = "timeline"
	gaps     = "datagaps"
	places   = "favorites"
	account  = "userinfo"
	sources  = "locationsources"
	geocoded = "reversegeocodinglocation"
)

// addresses are those of the stays in the period.
var addresses = part{geocoded, "reverse-geocoding.json", "reverseGeocodingLocation", false, "exportingReverseGeocodingData", "Exporting reverse geocoding data...", []list{
	{"locations", `SELECT ` + addressObject + ` FROM reverse_geocoding_location g WHERE g.id IN (SELECT geocoding_id FROM timeline_stays WHERE user_id = @user AND timestamp` + during + `) ORDER BY g.id`}}}

var favorites = part{places, "favorites.json", "favorites", false, "exportingFavorites", "Exporting favorites...", []list{{"points", favoritePoints}, {"areas", favoriteAreas}}}

// parts are the other files, without those of the account and the location sources, which are not lists of rows.
var parts = []part{
	{"rawgps", "raw-gps-data.json", "rawGps", true, "exportingGpsData", "Exporting GPS data...", []list{
		{"points", `SELECT ` + pointObject + ` FROM gps_points WHERE user_id = @user AND timestamp` + during + `ORDER BY timestamp, id`}}},
	// The telemetry has a file of its own, because the Java backend refuses a file of points with a field that it does not know. It ignores files that it does not know.
	{"rawgps", "raw-gps-telemetry.json", "rawGpsTelemetry", true, "exportingGpsData", "Exporting GPS data...", []list{
		{"points", `SELECT ` + telemetryObject + ` FROM gps_points WHERE user_id = @user AND telemetry <> '{}' AND timestamp` + during + `ORDER BY timestamp, id`}}},
	{stays, "timeline-data.json", "timeline", true, "exportingTimelineData", "Exporting timeline data...", []list{
		{"stays", `SELECT ` + stayObject + ` FROM timeline_stays s WHERE s.user_id = @user AND s.timestamp` + during + `ORDER BY s.timestamp`},
		{"trips", `SELECT ` + tripObject + ` FROM timeline_trips t WHERE t.user_id = @user AND t.timestamp` + during + `ORDER BY t.timestamp`},
		{"dataGaps", `SELECT ` + gapObject + ` FROM timeline_data_gaps WHERE user_id = @user AND ` + gapDuring + ` ORDER BY start_time`}}},
	{gaps, "data-gaps.json", "dataGaps", true, "exportingDataGaps", "Exporting data gaps...", []list{
		{"dataGaps", `SELECT ` + gapObject + ` FROM timeline_data_gaps WHERE user_id = @user AND ` + gapDuring + ` ORDER BY start_time`}}},
	{"timelinelabels", "timeline-labels.json", "timelinelabels", true, "exportingTimelineLabels", "Exporting timeline labels...", []list{
		{"timelineLabels", `SELECT ` + labelObject + ` FROM timeline_labels WHERE user_id = @user AND start_time <= @to AND (end_time IS NULL OR end_time >= @from) ORDER BY start_time DESC`}}},
	{"timelineedits", "timeline-edits.json", "timelineedits", false, "exportingTimelineEdits", "Exporting timeline edits...", []list{
		{"edits", `SELECT ` + editObject + ` FROM timeline_edits WHERE user_id = @user AND affected_from < @to AND affected_to > @from ORDER BY seq`}}},
	{"tripworkspace", "trip-workspace.json", "tripworkspace", false, "exportingTripWorkspace", "Exporting trip workspace...", []list{
		{"trips", `SELECT ` + workspaceObject + ` FROM trips t WHERE t.user_id = @user ORDER BY t.start_time DESC`}}},
	{"notificationtemplates", "notification-templates.json", "notificationtemplates", false, "exportingNotificationTemplates", "Exporting notification templates...", []list{
		{"templates", `SELECT ` + templateObject + ` FROM notification_templates WHERE user_id = @user ORDER BY updated_at DESC`}}},
	{"geofencing", "geofencing.json", "geofencing", false, "exportingGeofencingRules", "Exporting geofencing rules...", []list{
		{"rules", `SELECT ` + ruleObject + ` FROM geofence_rules r WHERE r.owner_user_id = @user ORDER BY r.updated_at DESC`}}},
	{"notes", "notes.json", "notes", true, "exportingNotes", "Exporting notes...", []list{
		{"notes", `SELECT ` + noteObject + ` FROM timeline_notes WHERE user_id = @user AND deleted_at IS NULL AND event_time` + during + `ORDER BY event_time, id`}}},
	{"weathersamples", "weather-samples.json", "weathersamples", true, "exportingWeatherSamples", "Exporting weather samples...", []list{
		{"samples", `SELECT ` + sampleObject + ` FROM weather_samples WHERE user_id = @user AND observed_at` + during + `ORDER BY observed_at, id`}}},
	{"mapmatching", "map-matching.json", "mapmatching", true, "exportingMapMatchingData", "Exporting map matching data...", []list{
		{"pathMatches", `SELECT ` + wayObject + ` FROM timeline_trip_path_matches m JOIN timeline_trips t ON t.id = m.trip_id WHERE m.user_id = @user AND m.status = 'MATCHED'
			AND m.matched_segments_json IS NOT NULL AND t.timestamp` + during + `ORDER BY t.timestamp, m.id`}}},
}

// needs tells which places the stays of a period refer to.
func (s store) needs(ctx context.Context, from, to time.Time) (favorites, addresses bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(favorite_id) > 0, count(geocoding_id) > 0 FROM timeline_stays WHERE user_id = @user AND timestamp`+during, s.args(from, to)).Scan(&favorites, &addresses)
	return favorites, addresses, err
}

func (s store) account(ctx context.Context) (object []byte, err error) {
	err = s.db.QueryRow(ctx, `SELECT json_build_object('userId', id, 'email', email, 'fullName', full_name, `+pairs(utc("createdAt", "created_at"))+`, 'preferences', jsonb_strip_nulls(timeline_preferences))::text
		FROM users WHERE id = @user`, pg.Args{"user": s.userID}).Scan(&object)
	return object, err
}

type source struct {
	ID               string  `json:"id"`
	Type             string  `json:"type"`
	Username         *string `json:"username"`
	PasswordHash     *string `json:"passwordHash"`
	Token            *string `json:"token"`
	DeviceID         *string `json:"deviceId"`
	Secret           *string `json:"payloadEncryptionSecret"`
	SecretKeyID      *string `json:"-"`
	Active           bool    `json:"active"`
	ConnectionType   string  `json:"connectionType"`
	Filter           bool    `json:"filterInaccurateData"`
	MaxAccuracy      *int    `json:"maxAllowedAccuracy"`
	MaxSpeed         *int    `json:"maxAllowedSpeed"`
	Duplicates       bool    `json:"enableDuplicateDetection"`
	DuplicateMinutes *int    `json:"duplicateDetectionThresholdMinutes"`
}

// sources have their secrets still encrypted.
func (s store) sources(ctx context.Context) ([]source, error) {
	return pg.List[source](ctx, s.db, `SELECT id::text AS id, coalesce(source_type, 'UNKNOWN') AS type, username, password_hash, token, device_id,
			nullif(trim(payload_encryption_secret_encrypted), '') AS secret, payload_encryption_secret_key_id AS secret_key_id, active, coalesce(connection_type, 'HTTP') AS connection_type,
			coalesce(filter_inaccurate_data, false) AS filter, max_allowed_accuracy AS max_accuracy, max_allowed_speed AS max_speed,
			coalesce(enable_duplicate_detection, false) AS duplicates, duplicate_detection_threshold_minutes AS duplicate_minutes
		FROM gps_source_config WHERE user_id = @user ORDER BY id`, pg.Args{"user": s.userID})
}
