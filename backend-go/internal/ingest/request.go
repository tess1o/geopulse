package ingest

import (
	"encoding/json/jsontext"
	"net/http"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type bodyRequest[T any] struct{ Body T }

func (q *bodyRequest[T]) Read(p *web.Parameters) {
	p.BodyWith(&q.Body, func(w http.ResponseWriter, r *http.Request) error {
		_, err := read(w, r, &q.Body)
		return err
	})
}

type ownTracksBody struct{}

type ownTracksRequest struct {
	Device string
	Raw    jsontext.Value
	Given  bool
}

func (q *ownTracksRequest) Read(p *web.Parameters) {
	p.Header("X-Limit-D", &q.Device, "OwnTracks device identifier. When missing, the device is taken from the message topic (`owntracks/<user>/<device>`).", "phone")
	q.readBody(p)
}

func (q *ownTracksRequest) readBody(p *web.Parameters) {
	p.BodyWith(&ownTracksBody{}, func(w http.ResponseWriter, r *http.Request) (err error) {
		q.Given, err = read(w, r, &q.Raw)
		return err
	})
}

type loggerRequest ownTracksRequest

func (q *loggerRequest) Read(p *web.Parameters) {
	p.Header("X-Limit-D", &q.Device, "Device identifier stored with the GPS point. Optional.", "phone")
	(*ownTracksRequest)(q).readBody(p)
}

type homeAssistantRequest[T any] struct {
	bodyRequest[T]
	APIKey string
}

func (q *homeAssistantRequest[T]) Read(p *web.Parameters) {
	p.Header("X-API-Key", &q.APIKey, "Token of the GPS source or a personal API token, when the `Authorization` header is not sent.")
	q.bodyRequest.Read(p)
}

type appRequest struct {
	bodyRequest[appPoints]
	Device string
}

func (q *appRequest) Read(p *web.Parameters) {
	p.Header("X-Device-Id", &q.Device, "Device identifier stored with the points. Defaults to `MOBILE APP`.", "pixel-8")
	q.bodyRequest.Read(p)
}

type statsRequest struct{ APIKey string }

func (q *statsRequest) Read(p *web.Parameters) {
	p.Query("api_key", &q.APIKey, "Token of the Dawarich GPS source.")
}

// The schema views include tracker fields that are accepted but never decoded.
func (ownTracksBody) SchemaOf() any { return ownTracksSent{} }

//openapi:schema OwnTracksLocationMessage
type ownTracksSent struct {
	Cog         string         `json:"cog"`
	Batt        float64        `json:"batt"`
	Lat         float64        `json:"lat"`
	Lon         float64        `json:"lon"`
	Acc         float64        `json:"acc"`
	Bs          string         `json:"bs"`
	Inrids      []string       `json:"inrids"`
	P           string         `json:"p"`
	Poi         string         `json:"poi"`
	Tag         string         `json:"tag"`
	Vel         float64        `json:"vel"`
	Vac         string         `json:"vac"`
	Inregions   []string       `json:"inregions"`
	Topic       string         `json:"topic"`
	T           string         `json:"t"`
	Conn        string         `json:"conn"`
	M           string         `json:"m"`
	Tst         int64          `json:"tst"`
	Alt         float64        `json:"alt"`
	MessageType string         `json:"_type"`
	Tid         string         `json:"tid"`
	Bssid       string         `json:"bssid"`
	Ssid        string         `json:"ssid"`
	Ext         map[string]any `json:"ext"`
	CreatedAt   int64          `json:"created_at"`
	// Encrypted message, when `_type` is `encrypted`.
	Data string `json:"data"`
}

func (colota) SchemaOf() any { return colotaSent{} }

//openapi:schema ColotaLocationMessage
type colotaSent struct {
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
	Acc  float64 `json:"acc"`
	Tst  int64   `json:"tst"`
	Alt  float64 `json:"alt"`
	Vel  float64 `json:"vel"`
	Batt float64 `json:"batt"`
	Bs   int     `json:"bs"`
	Bear float64 `json:"bear"`
}

func (overlandGeometry) SchemaOf() any { return overlandGeometrySent{} }

//openapi:schema Geometry
type overlandGeometrySent struct {
	Type        string    `json:"type"`
	Coordinates []float64 `json:"coordinates"`
}

func (overlandProperties) SchemaOf() any { return overlandPropertiesSent{} }

//openapi:schema Properties
type overlandPropertiesSent struct {
	Speed              float64   `json:"speed"`
	BatteryState       string    `json:"battery_state"`
	BatteryLevel       float64   `json:"battery_level"`
	Motion             []any     `json:"motion"`
	Timestamp          time.Time `json:"timestamp"`
	SpeedAccuracy      float64   `json:"speed_accuracy"`
	HorizontalAccuracy float64   `json:"horizontal_accuracy"`
	VerticalAccuracy   float64   `json:"vertical_accuracy"`
	Wifi               string    `json:"wifi"`
	Course             int       `json:"course"`
	Altitude           float64   `json:"altitude"`
	CourseAccuracy     float64   `json:"course_accuracy"`
	DeviceId           string    `json:"device_id"`
}

func (dawarich) SchemaOf() any { return dawarichSent{} }

//openapi:schema DawarichPayload
type dawarichSent struct {
	Locations []dawarichLocationSent `json:"locations"`
}

//openapi:schema DawarichLocation
type dawarichLocationSent struct {
	Type       string                 `json:"type"`
	Geometry   dawarichGeometrySent   `json:"geometry"`
	Properties dawarichPropertiesSent `json:"properties"`
}

//openapi:schema DawarichGeometry
type dawarichGeometrySent struct {
	Type        string    `json:"type"`
	Coordinates []float64 `json:"coordinates"`
	Longitude   float64   `json:"longitude"`
	Latitude    float64   `json:"latitude"`
}

//openapi:schema DawarichProperties
type dawarichPropertiesSent struct {
	TrackId            string    `json:"track_id"`
	CourseAccuracy     float64   `json:"course_accuracy"`
	Timestamp          time.Time `json:"timestamp"`
	Altitude           float64   `json:"altitude"`
	Speed              float64   `json:"speed"`
	HorizontalAccuracy float64   `json:"horizontal_accuracy"`
	VerticalAccuracy   float64   `json:"vertical_accuracy"`
	DeviceId           string    `json:"device_id"`
	SpeedAccuracy      float64   `json:"speed_accuracy"`
	Course             float64   `json:"course"`
}

func (traccarPosition) SchemaOf() any { return traccarPositionSent{} }

//openapi:schema TraccarPosition
type traccarPositionSent struct {
	Id        int64   `json:"id"`
	Protocol  string  `json:"protocol"`
	DeviceId  int64   `json:"deviceId"`
	Valid     bool    `json:"valid"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Altitude  float64 `json:"altitude"`
	Speed     float64 `json:"speed"`
	Course    float64 `json:"course"`
	Address   string  `json:"address"`
	Accuracy  float64 `json:"accuracy"`
	// Cell towers and Wi-Fi access points reported by the device.
	Network     struct{} `json:"network"`
	GeofenceIds []int64  `json:"geofenceIds"`
	// Date-time as ISO-8601 text or epoch seconds or milliseconds.
	ServerTime string `json:"serverTime" example:"2025-06-07T09:15:30.000+00:00"`
	// Date-time as ISO-8601 text or epoch seconds or milliseconds.
	DeviceTime string `json:"deviceTime" example:"2025-06-07T09:15:30.000+00:00"`
	// Date-time as ISO-8601 text or epoch seconds or milliseconds.
	FixTime    string         `json:"fixTime" example:"2025-06-07T09:15:30.000+00:00"`
	Attributes map[string]any `json:"attributes"`
}

func (traccarDevice) SchemaOf() any { return traccarDeviceSent{} }

//openapi:schema TraccarDevice
type traccarDeviceSent struct {
	Id         int64          `json:"id"`
	Attributes map[string]any `json:"attributes"`
	GroupId    int64          `json:"groupId"`
	CalendarId int64          `json:"calendarId"`
	Name       string         `json:"name"`
	UniqueId   string         `json:"uniqueId"`
	Status     string         `json:"status"`
	// Date-time as ISO-8601 text or epoch seconds or milliseconds.
	LastUpdate string `json:"lastUpdate" example:"2025-06-07T09:15:30.000+00:00"`
	PositionId int64  `json:"positionId"`
	Phone      string `json:"phone"`
	Model      string `json:"model"`
	Contact    string `json:"contact"`
	Category   string `json:"category"`
	Disabled   bool   `json:"disabled"`
	// Date-time as ISO-8601 text or epoch seconds or milliseconds.
	ExpirationTime string `json:"expirationTime" example:"2025-06-07T09:15:30.000+00:00"`
}
