package export

import (
	"archive/zip"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"strings"
	"time"
)

// A debug export has everything that is needed to calculate the timeline again, but nobody can tell from it where the user was: all places are moved
// by the same distance to the east, and names are replaced.

const (
	debugVersion = "1.2"
	edgeContext  = time.Hour // before and after what is asked for

	// How places are found; the values of the program are fixed.
	geocodingToleranceMeters = 25
	areaEdgeMeters           = 15
)

type debugOptions struct {
	shift         float64 // degrees to the east
	timeline      bool
	configuration bool
	description   *string
	time          *time.Time
}

type object map[string]any

func (s *Service) writeDebug(ctx context.Context, db store, j *job, out io.Writer) error {
	q := j.Debug
	from, to, err := db.wholeEvents(ctx, j.From, j.To)
	if err != nil {
		return err
	}
	from, to = from.Add(-edgeContext), to.Add(edgeContext)
	j.report(10, "collectingTimeline", "Collecting timeline data...", nil)
	a := anonymizer{shift: q.shift, favorites: map[string]string{}, addresses: map[string]string{}, labels: map[string]map[string]string{}}

	collected := map[string][]object{}
	for name, sql := range map[string]string{"points": favoritePoints, "areas": favoriteAreas, "addresses": debugAddresses, "edits": debugEdits, "stays": debugStays, "trips": debugTrips, "gaps": debugGaps} {
		if collected[name], err = db.list(ctx, sql, from, to); err != nil {
			return err
		}
	}
	places := a.favoritePoints(collected["points"])
	areas := a.favoriteAreas(collected["areas"])
	a.anonymizeAddresses(collected["addresses"])
	a.anonymizeEdits(collected["edits"])
	a.anonymizeTimeline(collected["stays"], collected["trips"])

	config, err := s.configs.In(db.db).ForUser(ctx, db.userID)
	if err != nil {
		return err
	}
	water, err := s.water.Version(ctx, db.db)
	if err != nil {
		return err
	}
	facts, err := db.facts(ctx, from, to)
	if err != nil {
		return err
	}
	values, err := s.settings.Get(ctx)
	if err != nil {
		return err
	}
	instant := func(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
	period := func(from, to time.Time) object { return object{"start": instant(from), "end": instant(to)} }
	issue := object{"description": nil, "time": nil}
	if q.description != nil && strings.TrimSpace(*q.description) != "" {
		issue["description"] = strings.TrimSpace(*q.description)
	}
	if q.time != nil {
		issue["time"] = instant(*q.time)
	}
	metadata := object{
		"export_version": debugVersion, "export_date": instant(time.Now()), "app_version": s.version, "coordinate_shift_applied": true, "anonymization_applied": true,
		"timezone": facts.Timezone, "issue": issue, "requested_range": period(j.From, j.To), "exported_range": period(from, to), "original_date_range": period(from, to),
		"include_timeline": q.timeline, "include_configuration": q.configuration, "favorite_locations_count": len(places), "favorite_areas_count": len(areas),
		"reverse_geocoding_count": len(collected["addresses"]), "timeline_edit_count": len(collected["edits"]), "gps_point_count": facts.Points,
		"server_settings": object{"geocoding_cache_spatial_tolerance_meters": geocodingToleranceMeters, "geocoding_cache_max_bbox_area_km2": values.Int("geocoding.cache.max-bbox-area-km2"),
			"favorites_max_distance_from_area_meters": areaEdgeMeters},
		"gps_sources": jsontext.Value(facts.Sources), "timeline_status": jsontext.Value(facts.Status), "water": object{"boat_enabled": config.BoatEnabled, "dataset_available": water != ""},
	}
	if q.timeline {
		metadata["timeline_stay_count"], metadata["timeline_trip_count"], metadata["timeline_data_gap_count"] = len(collected["stays"]), len(collected["trips"]), len(collected["gaps"])
	}

	archive := zip.NewWriter(out)
	files := []struct {
		name    string
		content any
	}{
		{"metadata.json", metadata},
		{"favorite_locations.json", places},
		{"favorite_areas.json", areas},
		{"reverse_geocoding.json", object{"dataType": "reverseGeocodingLocation", "exportDate": instant(time.Now()), "locations": collected["addresses"]}},
		{"timeline_edits.json", object{"dataType": "timelineedits", "exportDate": instant(time.Now()), "edits": collected["edits"]}},
	}
	if q.configuration {
		files = append(files, struct {
			name    string
			content any
		}{"timeline_config.json", config})
	}
	if q.timeline {
		files = append(files, struct {
			name    string
			content any
		}{"timeline.json", object{"dataType": "timeline", "exportDate": instant(time.Now()), "startDate": instant(from), "endDate": instant(to), "stays": collected["stays"],
			"trips": collected["trips"], "dataGaps": collected["gaps"]}})
	}
	for _, f := range files {
		if err := addJSON(archive, f.name, f.content, jsontext.Multiline(true), json.Deterministic(true)); err != nil {
			return err
		}
	}
	if err := s.addDebugPoints(ctx, archive, db, j, from, to, water, &a); err != nil {
		return err
	}
	return archive.Close()
}

type debugPoint struct {
	Type        string   `json:"_type"`
	Lat         float64  `json:"lat"`
	Lon         float64  `json:"lon"`
	Time        int64    `json:"tst"`
	TimeMs      int64    `json:"tst_ms"`
	Accuracy    *float64 `json:"acc"`
	Velocity    *float64 `json:"vel"`
	Altitude    *float64 `json:"alt"`
	Battery     *float64 `json:"batt"`
	CreatedAt   *int64   `json:"created_at,omitzero"`
	CreatedAtMs *int64   `json:"created_at_ms,omitzero"`
	SourceType  *string  `json:"source_type"`
	OnWater     *bool    `json:"on_water,omitzero"`
}

func (s *Service) addDebugPoints(ctx context.Context, archive *zip.Writer, db store, j *job, from, to time.Time, water string, a *anonymizer) error {
	j.report(20, "exportingGpsPoints", "Exporting GPS points...", nil)
	file, err := archive.Create("gps_data.json")
	if err != nil {
		return err
	}
	batch, err := s.option(ctx, "batch-size")
	if err != nil {
		return err
	}
	separator := "["
	if err := db.debugPoints(ctx, from, to, water, func(p *point, onWater *bool, number, total int64) error {
		if _, err := io.WriteString(file, separator); err != nil {
			return err
		}
		separator = ","
		if number%int64(max(1, batch)) == 0 {
			j.report(20+int(70*number/total), "streamingRecordsProgress", fmt.Sprintf("Exporting GPS points %d / %d", number, total), map[string]any{"written": number, "total": total})
		}
		d := debugPoint{Type: "location", Lat: p.Lat, Lon: a.move(p.Lon), Time: p.Time.Unix(), TimeMs: p.Time.UnixMilli(), Accuracy: p.Accuracy, Velocity: p.Velocity, Altitude: p.Altitude,
			Battery: p.Battery, SourceType: p.SourceType, OnWater: onWater}
		if p.CreatedAt != nil {
			d.CreatedAt, d.CreatedAtMs = new(p.CreatedAt.Unix()), new(p.CreatedAt.UnixMilli())
		}
		return json.MarshalWrite(file, d)
	}); err != nil {
		return err
	}
	if separator == "[" {
		_, err = io.WriteString(file, "[]")
	} else {
		_, err = io.WriteString(file, "]")
	}
	return err
}

// anonymizer moves places and gives the same name to what had the same name.
type anonymizer struct {
	shift                float64
	favorites, addresses map[string]string            // names by ID
	labels               map[string]map[string]string // of each kind
}

func (a *anonymizer) move(lon float64) float64 {
	lon += a.shift
	for lon > 180 {
		lon -= 360
	}
	for lon < -180 {
		lon += 360
	}
	return lon
}

func (a *anonymizer) moveAll(o object, names ...string) {
	for _, name := range names {
		if lon, ok := o[name].(float64); ok {
			o[name] = a.move(lon)
		}
	}
}

func (a *anonymizer) label(kind string, name any) any {
	text, ok := name.(string)
	if !ok {
		return nil
	}
	if a.labels[kind] == nil {
		a.labels[kind] = map[string]string{}
	}
	if a.labels[kind][text] == "" {
		a.labels[kind][text] = fmt.Sprint(kind, " ", len(a.labels[kind])+1)
	}
	return a.labels[kind][text]
}

// location names a place like the favorite or address it belongs to.
func (a *anonymizer) location(favoriteID, addressID, name any) any {
	if known, ok := a.favorites[fmt.Sprint(favoriteID)]; ok {
		return known
	}
	if known, ok := a.addresses[fmt.Sprint(addressID)]; ok {
		return known
	}
	return a.label("Place", name)
}

// withValidity copies when a favorite was valid.
func withValidity(to, from object) object {
	for _, name := range []string{"historyId", "validFrom", "validUntil"} {
		if from[name] != nil {
			to[name] = from[name]
		}
	}
	return to
}

func (a *anonymizer) favoritePoints(points []object) []object {
	all := []object{}
	for i, p := range points {
		name := fmt.Sprint("Location ", i+1)
		a.favorites[fmt.Sprint(p["id"])] = name
		a.moveAll(p, "longitude")
		all = append(all, withValidity(object{"id": p["id"], "name": name, "type": "POINT", "latitude": p["latitude"], "longitude": p["longitude"]}, p))
	}
	return all
}

func (a *anonymizer) favoriteAreas(areas []object) []object {
	all := []object{}
	for i, area := range areas {
		name := fmt.Sprint("Area ", i+1)
		a.favorites[fmt.Sprint(area["id"])] = name
		a.moveAll(area, "northEastLongitude", "southWestLongitude")
		a.moveRings(area["geometry"])
		all = append(all, withValidity(object{"id": area["id"], "name": name, "type": "AREA", "geometry": area["geometry"], "northEastLat": area["northEastLatitude"],
			"northEastLon": area["northEastLongitude"], "southWestLat": area["southWestLatitude"], "southWestLon": area["southWestLongitude"], "city": nil, "country": nil}, area))
	}
	return all
}

// moveRings moves all positions of GeoJSON, in which the longitude is first.
func (a *anonymizer) moveRings(v any) {
	switch v := v.(type) {
	case map[string]any:
		a.moveRings(v["coordinates"])
	case []any:
		if len(v) >= 2 {
			if lon, ok := v[0].(float64); ok {
				v[0] = a.move(lon)
				return
			}
		}
		for _, inner := range v {
			a.moveRings(inner)
		}
	}
}

func (a *anonymizer) anonymizeAddresses(addresses []object) {
	for _, g := range addresses {
		a.moveAll(g, "requestLongitude", "resultLongitude", "boundingBoxNorthEastLongitude", "boundingBoxSouthWestLongitude")
		name := a.label("Place", g["displayName"])
		a.addresses[fmt.Sprint(g["id"])] = fmt.Sprint(name)
		g["displayName"], g["city"], g["country"] = name, a.label("City", g["city"]), a.label("Country", g["country"])
	}
}

func (a *anonymizer) anonymizeEdits(edits []object) {
	for _, e := range edits {
		a.moveAll(e, "longitude")
		e["placeName"] = a.location(e["favoriteId"], e["geocodingId"], e["placeName"])
		for _, name := range []string{"payload", "beforeValues"} {
			a.anonymizeValues(e[name])
		}
	}
}

// anonymizeValues changes the values of a correction, also those in lists and objects: no name and no place may be left.
func (a *anonymizer) anonymizeValues(v any) {
	switch v := v.(type) {
	case map[string]any:
		for name, value := range v {
			lower := strings.ToLower(name)
			switch value := value.(type) {
			case float64:
				if strings.HasSuffix(lower, "longitude") || strings.HasSuffix(lower, "lon") {
					v[name] = a.move(value)
				}
			case string:
				if strings.HasSuffix(lower, "locationname") || strings.HasSuffix(lower, "visitname") || strings.HasSuffix(lower, "placename") {
					v[name] = a.label("Place", value)
				}
			default:
				a.anonymizeValues(value)
			}
		}
	case []any:
		for _, inner := range v {
			a.anonymizeValues(inner)
		}
	}
}

func (a *anonymizer) anonymizeTimeline(stays, trips []object) {
	for _, s := range stays {
		a.moveAll(s, "longitude")
		s["address"] = a.location(s["favoriteId"], s["geocodingId"], s["address"])
		if s["visitName"] != nil {
			s["visitName"] = a.label("Place", s["visitName"])
		}
	}
	for _, t := range trips {
		a.moveAll(t, "startLongitude", "endLongitude")
	}
}
