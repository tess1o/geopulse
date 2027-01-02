package trip

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"math"
	"sync"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/valhalla"
)

const (
	walkUpTo  = 2_000     // meters
	driveUpTo = 1_000_000 // farther than that somebody flies, or takes a train or ferry

	routesAtOnce   = 4
	routeTolerance = 8.0 // meters the line may be away from the road
)

// costings are what Valhalla calls the modes. A straight line needs no route.
var costings = map[string]string{"WALK": "pedestrian", "BICYCLE": "bicycle", "DRIVE": "auto"}

// Route returns the line through all stops with a position, on roads where that is possible.
func (s *Service) Route(ctx context.Context, userID uuid.UUID, tripID int64) (*Plan, error) {
	all, err := s.Stops(ctx, userID, tripID)
	if err != nil {
		return nil, err
	}
	var stops []Stop
	for _, stop := range all {
		if stop.Latitude != nil && stop.Longitude != nil {
			stops = append(stops, stop)
		}
	}
	server, err := s.router.roads.Server(ctx)
	if err != nil {
		return nil, err
	}
	plan := &Plan{RoutingAvailable: server != nil, Legs: make([]Leg, max(0, len(stops)-1))}
	slots := make(chan struct{}, routesAtOnce)
	var routes sync.WaitGroup
	for i := range plan.Legs {
		leg := &plan.Legs[i]
		*leg = straight(&stops[i], &stops[i+1])
		costing := costings[string(leg.ResolvedMode)]
		if server == nil || costing == "" {
			continue
		}
		routes.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			s.router.follow(ctx, server, costing, leg)
		})
	}
	routes.Wait()
	return plan, nil
}

func straight(from, to *Stop) Leg {
	leg := Leg{FromItemID: from.ID, ToItemID: to.ID, RequestedMode: to.TravelMode,
		Coordinates:    [][2]float64{{*from.Latitude, *from.Longitude}, {*to.Latitude, *to.Longitude}},
		DistanceMeters: geo.Distance(*from.Latitude, *from.Longitude, *to.Latitude, *to.Longitude)}
	leg.ResolvedMode = travelMode(to.TravelMode, leg.DistanceMeters)
	return leg
}

func travelMode(wanted *mode, meters float64) mode {
	switch {
	case wanted != nil:
		return *wanted
	case meters <= walkUpTo:
		return "WALK"
	case meters <= driveUpTo:
		return "DRIVE"
	}
	return "STRAIGHT"
}

// router keeps the routes it has got for a day, and also that there is none.
type router struct {
	roads *valhalla.Client

	mu     sync.Mutex
	routes map[routeKey]keptRoute
}

type routeKey struct {
	server, costing string
	from, to        valhalla.Position
}

type keptRoute struct {
	route *valhalla.Route // nil when there is none
	until time.Time
}

const (
	keepRoutes = 24 * time.Hour
	maxRoutes  = 5000
)

func newRouter(roads *valhalla.Client) *router {
	return &router{roads: roads, routes: map[routeKey]keptRoute{}}
}

// follow puts a leg on the road. When there is no way, or the server does not answer, it stays a straight line.
func (r *router) follow(ctx context.Context, server *valhalla.Server, costing string, leg *Leg) {
	// About a meter, so that a stop that was moved a little needs no new route
	position := func(p [2]float64) valhalla.Position {
		return valhalla.Position{Lat: math.Round(p[0]*1e5) / 1e5, Lon: math.Round(p[1]*1e5) / 1e5}
	}
	route, err := r.route(ctx, server, routeKey{server.URL, costing, position(leg.Coordinates[0]), position(leg.Coordinates[1])})
	if err != nil {
		slog.Debug("no route for a leg of a plan", "from", leg.FromItemID, "to", leg.ToItemID, "error", err)
	}
	if route == nil {
		leg.ResolvedMode = "STRAIGHT"
		return
	}
	leg.Routed, leg.DurationSeconds = true, route.Seconds
	leg.Coordinates = make([][2]float64, len(route.Points))
	for i, p := range route.Points {
		leg.Coordinates[i] = [2]float64{p.Lat, p.Lon}
	}
	if route.Meters != nil {
		leg.DistanceMeters = *route.Meters
	}
}

func (r *router) route(ctx context.Context, server *valhalla.Server, key routeKey) (*valhalla.Route, error) {
	r.mu.Lock()
	kept, ok := r.routes[key]
	r.mu.Unlock()
	if ok && time.Now().Before(kept.until) {
		return kept.route, nil
	}
	route, err := server.Route(ctx, key.costing, key.from, key.to)
	if err != nil && !errors.Is(err, valhalla.ErrNoRoute) {
		return nil, err // it may work the next time
	}
	if route != nil {
		route.Points = geo.Simplify(nil, route.Points, func(p *valhalla.Position) (lat, lon float64) { return p.Lat, p.Lon }, routeTolerance)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.routes) >= maxRoutes {
		maps.DeleteFunc(r.routes, func(_ routeKey, k keptRoute) bool { return time.Now().After(k.until) })
		for old := range r.routes { // any of them
			if len(r.routes) < maxRoutes {
				break
			}
			delete(r.routes, old)
		}
	}
	r.routes[key] = keptRoute{route, time.Now().Add(keepRoutes)}
	return route, nil
}
