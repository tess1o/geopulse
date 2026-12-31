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
	h := handler{service}
	r.User("GET /coverage/status", h.status)
	r.User("PUT /coverage/settings", h.settings)
	r.User("POST /coverage/recalculations", h.recalculate)
	r.User("GET /coverage/cells", h.cells)
	r.User("GET /coverage/tiles/{z}/{x}/{y}", h.tile)
	r.User("GET /coverage/summary", h.summary)
}

func (h handler) status(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	status, err := h.Status(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, status)
}

func (h handler) settings(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if _, err := web.ReadOptionalJSON(w, r, &body, 1<<10); err != nil {
		return err
	}
	if body.Enabled == nil {
		return problem.BadRequest("COVERAGE_ENABLED_REQUIRED", "enabled is required").With(map[string]any{"field": "enabled"})
	}
	if err := h.Enable(r.Context(), userID, *body.Enabled); err != nil {
		return err
	}
	return h.status(w, r, userID)
}

func (h handler) recalculate(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	if _, err := h.open(r.Context(), userID); err != nil {
		return err
	}
	if err := h.Recalculate(r.Context(), userID); err != nil {
		return err
	}
	return h.status(w, r, userID)
}

// readGrid reads the size of the cells, which is 50 without one.
func readGrid(r *http.Request) (int, error) {
	grid := 50
	err := web.Int(r, "grid", &grid)
	return grid, err
}

// checkGrid is for after the user is known to have coverage.
func checkGrid(r *http.Request, grid int, needed bool) error {
	if missing := r.URL.Query().Get("grid") == ""; missing && needed {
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

type cellsResponse struct {
	Grid      int    `json:"gridMeters"`
	Truncated bool   `json:"truncated"`
	Cells     []cell `json:"cells"`
}

func (h handler) cells(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	grid, err := readGrid(r)
	if err != nil {
		return err
	}
	limit := maxCells
	if err := web.Int(r, "limit", &limit); err != nil {
		return err
	}
	if limit < 1 {
		check := problem.Check{Query: true}
		check.Range("limit", &limit, 1, maxCells, "must be greater than or equal to 1", "")
		return check.Err()
	}
	db, err := h.open(r.Context(), userID)
	if err != nil {
		return err
	}
	corners, err := readCorners(r.URL.Query().Get("bbox"))
	if err != nil {
		return err
	}
	if err := checkGrid(r, grid, false); err != nil {
		return err
	}
	limit = min(limit, maxCells)
	view := viewBox(min(corners[0], corners[2]), min(corners[1], corners[3]), max(corners[0], corners[2]), max(corners[1], corners[3]), grid)
	cells, err := db.cells(r.Context(), view, limit+1)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, cellsResponse{grid, len(cells) > limit, cells[:min(len(cells), limit)]})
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

func (h handler) tile(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	z, err := strconv.ParseInt(r.PathValue("z"), 10, 32)
	x, err1 := strconv.ParseInt(r.PathValue("x"), 10, 64)
	y, err2 := strconv.ParseInt(r.PathValue("y"), 10, 64)
	if err != nil || err1 != nil || err2 != nil {
		return problem.NotFound("NOT_FOUND", "Resource not found")
	}
	grid, err := readGrid(r)
	if err != nil {
		return err
	}
	db, err := h.open(r.Context(), userID)
	if err != nil {
		return err
	}
	if err := checkGrid(r, grid, true); err != nil {
		return err
	}
	b, err := tileBox(int(z), x, y, grid)
	if err != nil {
		return err
	}
	cells, err := db.cells(r.Context(), b, 0)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, map[string]any{"gridMeters": grid, "cells": cells})
}

func (h handler) summary(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	grid, err := readGrid(r)
	if err != nil {
		return err
	}
	db, err := h.open(r.Context(), userID)
	if err != nil {
		return err
	}
	if err := checkGrid(r, grid, false); err != nil {
		return err
	}
	summary, err := db.summary(r.Context(), grid)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, summary)
}
