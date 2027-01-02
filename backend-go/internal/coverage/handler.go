package coverage

import (
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h, api := handler{service}, r.API("Coverage")
	api.User("GET /coverage/status", "CoverageResource_getCoverageStatus", h.status)
	api.User("PUT /coverage/settings", "CoverageResource_updateCoverageSettings", h.settings, web.Fails(400, "Invalid coverage settings"))
	api.User("POST /coverage/recalculations", "CoverageResource_recalculateCoverage", h.recalculate, web.Fails(403, "The authenticated user does not have permission to access this resource."))
	api.User("GET /coverage/cells", "CoverageResource_getCoverageCells", h.cells, web.Fails(400, "Invalid coverage query"), web.Fails(403, "The authenticated user does not have permission to access this resource."))
	api.User("GET /coverage/tiles/{z}/{x}/{y}", "CoverageResource_getCoverageTile", h.tile, web.Fails(400, "Invalid coverage tile or grid"), web.Fails(403, "The authenticated user does not have permission to access this resource."))
	api.User("GET /coverage/summary", "CoverageResource_getCoverageSummary", h.summary, web.Fails(400, "Invalid coverage grid"), web.Fails(403, "The authenticated user does not have permission to access this resource."), web.Fails(409, "Coverage is being rebuilt"))
}

//openapi:schema CoverageSettingsRequest
type settingsBody struct {
	Enabled *bool `json:"enabled" example:"true"`
}

type settingsRequest struct{ Body settingsBody }

func (q *settingsRequest) Read(p *web.Parameters) {
	p.BodyWith(&q.Body, func(w http.ResponseWriter, r *http.Request) error {
		_, err := web.ReadOptionalJSON(w, r, &q.Body, 1<<10)
		return err
	})
}

type gridRequest struct{ Grid *int }

func (q *gridRequest) Read(p *web.Parameters) {
	p.Query("grid", &q.Grid, "Grid cell size in meters: 20, 50 (default), 250, 1000, 5000, 20000, or 40000.", 50)
}

func (q gridRequest) size() int {
	if q.Grid == nil {
		return 50
	}
	return *q.Grid
}

type cellsRequest struct {
	gridRequest
	BBox  string
	Limit *int
}

func (q *cellsRequest) Read(p *web.Parameters) {
	q.gridRequest.Read(p)
	p.Query("bbox", &q.BBox, "Bounding box as `minLon,minLat,maxLon,maxLat` in degrees. Required.", "-9.25,38.69,-9.09,38.80")
	p.Query("limit", &q.Limit, "Maximum number of cells, up to 12000. Defaults to 12000.")
}

func (q *cellsRequest) Validate(c *problem.Check) {
	c.Range("limit", q.Limit, 1, math.MaxInt32, "must be greater than or equal to 1", "")
}

type tileRequest struct {
	gridRequest
	Z    int
	X, Y int64
}

func (q *tileRequest) Read(p *web.Parameters) {
	p.Path("x", &q.X, "Tile column, from 0 at -180° longitude.", 1206)
	p.Path("y", &q.Y, "Tile row, from 0 at the north edge.", 1540)
	p.Path("z", &q.Z, "Tile zoom, 0 to 24.", 12)
	p.Query("grid", &q.Grid, "Grid cell size in meters: 20, 50, 250, 1000, 5000, 20000, or 40000. Required.", 1000)
}

// Get coverage status
//
// Returns whether coverage is enabled for the signed-in user and the state of coverage processing: whether it is running, how many months of history are
// left to rebuild, whether the map is being rebuilt, the timestamp of the newest GPS point processed, and a revision that changes whenever the map or
// the area total changes.
func (h handler) status(r *http.Request, userID uuid.UUID, _ web.None) (*Status, error) {
	return h.Status(r.Context(), userID)
}

// Enable or disable coverage
//
// Turns coverage on or off for the signed-in user. Turning it on for the first time calculates coverage from existing GPS points in the background.
// Turning it off stops a calculation in progress once the month or batch of points it is saving is done; status reports processing until then. The
// coverage calculated so far is kept, and turning coverage back on continues from where it stopped and catches up with GPS changes made while it was
// off.
//
//openapi:answer Coverage settings updated
func (h handler) settings(r *http.Request, userID uuid.UUID, q settingsRequest) (*Status, error) {
	if q.Body.Enabled == nil {
		return nil, problem.BadRequest("COVERAGE_ENABLED_REQUIRED", "enabled is required").With(map[string]any{"field": "enabled"})
	}
	if err := h.Enable(r.Context(), userID, *q.Body.Enabled); err != nil {
		return nil, err
	}
	return h.Status(r.Context(), userID)
}

// Recalculate coverage
//
// Rebuilds coverage from all GPS points in the background, month by month. Coverage must be enabled. The previous map stays visible until the rebuild
// finishes.
//
//openapi:answer Coverage recalculation started
func (h handler) recalculate(r *http.Request, userID uuid.UUID, _ web.None) (*Status, error) {
	if _, err := h.open(r.Context(), userID); err != nil {
		return nil, err
	}
	if err := h.Recalculate(r.Context(), userID); err != nil {
		return nil, err
	}
	return h.Status(r.Context(), userID)
}

// checkGrid is for after the user is known to have coverage.
func checkGrid(grid int, missing, needed bool) error {
	if missing && needed {
		return problem.BadRequest("UNSUPPORTED_COVERAGE_GRID", "Unsupported grid size").With(map[string]any{"grid": "null"})
	}
	if !slices.Contains(grids, grid) {
		var shown any = grid
		if needed {
			shown = strconv.Itoa(grid)
		}
		return problem.BadRequest("UNSUPPORTED_COVERAGE_GRID", "Unsupported grid size").With(map[string]any{"grid": shown})
	}
	return nil
}

//openapi:schema CoverageCells
type cellsResponse struct {
	// Grid cell size in meters.
	Grid int `json:"gridMeters" example:"50"`
	// Whether the bounding box holds more cells than were returned.
	Truncated bool `json:"truncated"`
	// Cells as `[cellX, cellY, seenCount]`.
	Cells []cell `json:"cells" example:"[[11152, 6522, 3]]"`
}

// Get coverage cells
//
// Returns the explored grid cells inside a bounding box for drawing on a map, as `[cellX, cellY, seenCount]` in Web Mercator (EPSG:3857) cells of
// `gridMeters`: a cell spans `cellX * gridMeters` to `(cellX + 1) * gridMeters` in x, and the same for y. When the box holds more cells than `limit`,
// `truncated` is true. Coverage must be enabled.
//
//openapi:answer Coverage cells retrieved
func (h handler) cells(r *http.Request, userID uuid.UUID, q cellsRequest) (cellsResponse, error) {
	grid, limit := q.size(), maxCells
	if q.Limit != nil {
		limit = min(*q.Limit, maxCells)
	}
	db, err := h.open(r.Context(), userID)
	if err != nil {
		return cellsResponse{}, err
	}
	corners, err := readCorners(q.BBox)
	if err != nil {
		return cellsResponse{}, err
	}
	if err := checkGrid(grid, q.Grid == nil, false); err != nil {
		return cellsResponse{}, err
	}
	view := viewBox(min(corners[0], corners[2]), min(corners[1], corners[3]), max(corners[0], corners[2]), max(corners[1], corners[3]), grid)
	cells, err := db.cells(r.Context(), view, limit+1)
	return cellsResponse{grid, len(cells) > limit, cells[:min(len(cells), limit)]}, err
}

// readCorners reads two corners as longitude, latitude, longitude, latitude.
func readCorners(text string) (corners [4]float64, err error) {
	if strings.TrimSpace(text) == "" {
		return corners, problem.BadRequest("INVALID_BOUNDING_BOX", "bbox is required (minLon,minLat,maxLon,maxLat)")
	}
	parts := strings.Split(text, ",")
	invalid := problem.BadRequest("INVALID_BOUNDING_BOX", "Invalid bounding box")
	if len(parts) != len(corners) {
		return corners, invalid
	}
	for i, part := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil || math.IsNaN(v) || math.Abs(v) > [2]float64{180, 90}[i%2] {
			return corners, invalid
		}
		corners[i] = v
	}
	return corners, nil
}

//openapi:schema CoverageTile
type tileResponse struct {
	// Grid cell size in meters.
	Grid int `json:"gridMeters" example:"50"`
	// Cells as `[cellX, cellY, seenCount]`.
	Cells []cell `json:"cells" example:"[[11152, 6522, 3]]"`
}

// Get coverage tile
//
// Returns the explored grid cells that intersect the 256 px map tile `z/x/y` (XYZ scheme, Web Mercator), as `[cellX, cellY, seenCount]` in EPSG:3857
// cells of `gridMeters`. A cell that crosses a tile edge is returned for both tiles. A tile may hold at most 512 cells along a side, so its cells are
// never truncated; finer grids for the zoom fail with INVALID_COVERAGE_TILE, except the 40000 m grid, which is always allowed. Coverage must be enabled.
//
//openapi:answer Coverage tile retrieved
func (h handler) tile(r *http.Request, userID uuid.UUID, q tileRequest) (tileResponse, error) {
	grid := q.size()
	db, err := h.open(r.Context(), userID)
	if err != nil {
		return tileResponse{}, err
	}
	if err := checkGrid(grid, q.Grid == nil, true); err != nil {
		return tileResponse{}, err
	}
	b, err := tileBox(q.Z, q.X, q.Y, grid)
	if err != nil {
		return tileResponse{}, err
	}
	cells, err := db.cells(r.Context(), b, 0)
	return tileResponse{grid, cells}, err
}

// Get coverage summary
//
// Returns totals for one grid size, such as the number of explored cells and the covered area. Coverage must be enabled. While coverage is being rebuilt
// as a whole, as after enabling it or recalculating, the totals are incomplete and the request fails with COVERAGE_REBUILDING.
//
//openapi:answer Coverage summary retrieved
func (h handler) summary(r *http.Request, userID uuid.UUID, q gridRequest) (*Summary, error) {
	grid := q.size()
	db, err := h.open(r.Context(), userID)
	if err != nil {
		return nil, err
	}
	if err := checkGrid(grid, q.Grid == nil, false); err != nil {
		return nil, err
	}
	return db.summary(r.Context(), grid)
}
