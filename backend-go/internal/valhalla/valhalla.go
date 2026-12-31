// Package valhalla asks a Valhalla server for routes on roads and paths. An administrator sets its address.
package valhalla

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

type Client struct{ settings *settings.Store }

func New(settings *settings.Store) *Client { return &Client{settings} }

// Server is the server as it is configured at one moment.
type Server struct {
	URL           string
	connect, read time.Duration
}

// Server returns nil when no server is to be used.
func (c *Client) Server(ctx context.Context) (*Server, error) {
	v, err := c.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	provider, address := strings.ToLower(strings.TrimSpace(v.String("map-matching.provider"))), strings.TrimSpace(v.String("map-matching.valhalla.base-url"))
	if !v.Bool("map-matching.enabled") || provider != "" && provider != "valhalla" || address == "" {
		return nil, nil
	}
	return NewServer(v), nil
}

// NewServer takes the server from the settings, also when it is not to be used.
func NewServer(v settings.Values) *Server {
	wait := func(key string) time.Duration { return time.Duration(max(1, v.Int(key))) * time.Second }
	return &Server{strings.TrimRight(strings.TrimSpace(v.String("map-matching.valhalla.base-url")), "/"), wait("map-matching.valhalla.connect-timeout-seconds"), wait("map-matching.valhalla.read-timeout-seconds")}
}

type Position struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

type Route struct {
	Points  []Position
	Meters  *float64
	Seconds *float64
}

// ErrNoRoute is the answer when there is no way, such as over an ocean. Asking again would not help.
var ErrNoRoute = errors.New("there is no route")

// Route returns the way between two positions. Costing is how somebody travels: pedestrian, bicycle or auto.
func (s *Server) Route(ctx context.Context, costing string, from, to Position) (*Route, error) {
	request := struct {
		Locations  []Position `json:"locations"`
		Costing    string     `json:"costing"`
		Directions string     `json:"directions_type"`
	}{[]Position{from, to}, costing, "none"}
	var answer struct {
		Trip struct {
			Legs []struct {
				Shape   string `json:"shape"`
				Summary struct {
					Length *float64 `json:"length"` // km
					Time   *float64 `json:"time"`
				} `json:"summary"`
			} `json:"legs"`
		} `json:"trip"`
	}
	if err := s.post(ctx, "/route", request, &answer); StatusOf(err) == http.StatusBadRequest {
		return nil, ErrNoRoute
	} else if err != nil {
		return nil, err
	}
	if len(answer.Trip.Legs) == 0 {
		return nil, ErrNoRoute
	}
	leg := answer.Trip.Legs[0]
	route := &Route{Points: decode(leg.Shape), Seconds: leg.Summary.Time}
	if len(route.Points) < 2 {
		return nil, ErrNoRoute
	}
	if leg.Summary.Length != nil {
		route.Meters = new(*leg.Summary.Length * 1000)
	}
	return route, nil
}

// Fix is where and when somebody was.
type Fix struct {
	Position
	Time     time.Time
	Accuracy *float64
}

// Trace finds the roads or paths somebody has taken. There are several ways when Valhalla does not know how they are connected.
func (s *Server) Trace(ctx context.Context, costing string, fixes []Fix) (ways [][]Position, err error) {
	type location struct {
		Lat      float64  `json:"lat"`
		Lon      float64  `json:"lon"`
		Time     int64    `json:"time"`
		Accuracy *float64 `json:"accuracy,omitzero"`
		Type     string   `json:"type"`
	}
	request := struct {
		Shape         []location `json:"shape"`
		Costing       string     `json:"costing"`
		ShapeMatch    string     `json:"shape_match"`
		Format        string     `json:"format"`
		Directions    string     `json:"directions_type"`
		BeginTime     int64      `json:"begin_time"`
		UseTimestamps bool       `json:"use_timestamps"`
	}{Costing: costing, ShapeMatch: "map_snap", Format: "geojson", Directions: "none", BeginTime: fixes[0].Time.Unix(), UseTimestamps: true}
	for _, f := range fixes {
		request.Shape = append(request.Shape, location{f.Lat, f.Lon, f.Time.Unix(), f.Accuracy, "through"})
	}
	request.Shape[0].Type, request.Shape[len(fixes)-1].Type = "break", "break"

	type geometry struct {
		Coordinates [][]float64 `json:"coordinates"` // longitude before latitude
	}
	type legs struct {
		Legs []struct {
			Shape string `json:"shape"`
		} `json:"legs"`
	}
	var answer struct {
		Geometry geometry `json:"geometry"`
		Features []struct {
			Geometry geometry `json:"geometry"`
		} `json:"features"`
		Trip       legs `json:"trip"`
		Alternates []struct {
			Trip legs `json:"trip"`
		} `json:"alternates"`
	}
	if err := s.post(ctx, "/trace_route", request, &answer); err != nil {
		return nil, err
	}
	add := func(way []Position) {
		if len(way) >= 2 {
			ways = append(ways, way)
		}
	}
	join := func(l legs) (way []Position) {
		for _, leg := range l.Legs {
			way = append(way, decode(leg.Shape)...)
		}
		return way
	}
	coordinates := answer.Geometry.Coordinates
	if coordinates == nil {
		for _, f := range answer.Features {
			coordinates = append(coordinates, f.Geometry.Coordinates...)
		}
	}
	var way []Position
	for _, c := range coordinates {
		if len(c) >= 2 {
			way = append(way, Position{c[1], c[0]})
		}
	}
	if coordinates == nil {
		way = join(answer.Trip)
	}
	add(way)
	for _, a := range answer.Alternates {
		add(join(a.Trip))
	}
	return ways, nil
}

// Ping asks for the state of the server.
func (s *Server) Ping(ctx context.Context) error {
	return s.send(ctx, http.MethodGet, "/status", nil, nil)
}

// StatusError is an answer that is not 200, with what the server said.
type StatusError struct {
	path   string
	Status int
	Text   string
}

func (e *StatusError) Error() string {
	text := fmt.Sprintf("Valhalla %s failed with HTTP %d", strings.TrimPrefix(e.path, "/"), e.Status)
	if e.Text != "" {
		text += ": " + e.Text
	}
	return text
}

// StatusOf is the status of an answer that was an error, or 0.
func StatusOf(err error) int {
	if e, ok := errors.AsType[*StatusError](err); ok {
		return e.Status
	}
	return 0
}

// TextOf is what the server said with an error, or "".
func TextOf(err error) string {
	if e, ok := errors.AsType[*StatusError](err); ok {
		return e.Text
	}
	return ""
}

// CodeOf is a short name of an error for administrators.
func CodeOf(err error) string {
	if status := StatusOf(err); status != 0 {
		return fmt.Sprint("HTTP_", status)
	}
	return "CONNECTION_FAILED"
}

// Temporary tells whether it may help to ask again later.
func Temporary(err error) bool {
	status := StatusOf(err)
	return status == 0 || status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500
}

const (
	maxAnswer = 32 << 20
	maxError  = 10_000
)

func (s *Server) post(ctx context.Context, path string, request, answer any) error {
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}
	return s.send(ctx, http.MethodPost, path, bytes.NewReader(body), answer)
}

func (s *Server) send(ctx context.Context, method, path string, body io.Reader, answer any) error {
	r, err := http.NewRequestWithContext(ctx, method, s.URL+path, body)
	if err != nil {
		return err
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	client := http.Client{Timeout: s.connect + s.read, Transport: &http.Transport{DialContext: (&net.Dialer{Timeout: s.connect}).DialContext, DisableKeepAlives: true}}
	response, err := client.Do(r)
	if err != nil {
		return fmt.Errorf("valhalla: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		text, _ := io.ReadAll(io.LimitReader(response.Body, maxError))
		return &StatusError{path, response.StatusCode, strings.TrimSpace(string(text))}
	}
	if answer == nil {
		return nil
	}
	if err := json.UnmarshalRead(io.LimitReader(response.Body, maxAnswer), answer); err != nil {
		return fmt.Errorf("valhalla: %w", err)
	}
	return nil
}

// decode reads an encoded polyline with six decimals. What is broken at the end of it is left out.
func decode(shape string) (points []Position) {
	var lat, lon int64
	next := func() (value int64, ok bool) {
		var bits int64
		for shift := 0; len(shape) > 0 && shift < 60; shift += 5 {
			b := int64(shape[0]) - 63
			shape = shape[1:]
			bits |= (b & 0x1f) << shift
			if b < 0x20 {
				if bits&1 != 0 {
					return ^(bits >> 1), true
				}
				return bits >> 1, true
			}
		}
		return 0, false
	}
	for {
		north, ok := next()
		if !ok {
			return points
		}
		east, ok := next()
		if !ok {
			return points
		}
		lat, lon = lat+north, lon+east
		points = append(points, Position{float64(lat) / 1e6, float64(lon) / 1e6})
	}
}
