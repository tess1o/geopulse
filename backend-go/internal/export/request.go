package export

import (
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

func (f *Format) UnmarshalText(text []byte) error {
	return web.OneOf(f, text, native, gpx, ownTracks, geoJSON, csv, debug)
}

func (l *gpxLayout) UnmarshalText(text []byte) error {
	return web.OneOf(l, text, oneFile, perTrip, perDay)
}

func (l *ownTracksLayout) UnmarshalText(text []byte) error {
	return web.OneOf(l, text, ocat, array)
}

type jobID struct{ ID uuid.UUID }

func (q *jobID) Read(p *web.Parameters) { p.Path("exportJobId", &q.ID, "Export job ID.") }

type tripID struct{ ID int64 }

func (q *tripID) Read(p *web.Parameters) {
	p.Path("tripId", &q.ID, "Timeline trip ID, as returned by the timeline endpoints.")
}

type stayID struct{ ID int64 }

func (q *stayID) Read(p *web.Parameters) {
	p.Path("stayId", &q.ID, "Timeline stay ID, as returned by the timeline endpoints.")
}

type jobsQuery struct{ Page, Size int }

func (q *jobsQuery) Read(p *web.Parameters) {
	q.Size = 10
	p.Query("page", &q.Page, "Page number, starting at 0.")
	p.Query("size", &q.Size, "Page size, from 1 to 50. Defaults to 10.")
}

type createExport struct{ body createRequest }

func (q *createExport) Read(p *web.Parameters) {
	p.BodyWith(&q.body, func(w http.ResponseWriter, r *http.Request) error {
		given, err := web.ReadOptionalJSON(w, r, &q.body, 1<<20)
		if err == nil && !given {
			err = problem.BadRequest("INVALID_EXPORT_REQUEST", "Request body is required")
		}
		return err
	})
}

type createDebugExport struct{ body debugRequest }

func (q *createDebugExport) Read(p *web.Parameters) {
	q.body = debugRequest{Timeline: true, Configuration: true}
	p.BodyWith(&q.body, func(w http.ResponseWriter, r *http.Request) error {
		_, err := web.ReadOptionalJSON(w, r, &q.body, 1<<20)
		return err
	})
}

//openapi:schema CreateExportRequest
type createRequest struct {
	// Export file format.
	Format *Format `json:"format" example:"gpx" openapi:"default=geopulse"`
	// Start of the range, inclusive (ISO-8601 instant).
	From *time.Time `json:"startTime" example:"2026-01-01T00:00:00Z" openapi:"required"`
	// End of the range, inclusive (ISO-8601 instant).
	To *time.Time `json:"endTime" example:"2026-01-31T23:59:59Z" openapi:"required"`
	// Data types to include in a geopulse export. Ignored by other formats, which always export raw GPS points.
	Types []string `json:"dataTypes" example:"[\"rawgps\", \"timeline\", \"favorites\"]" openapi:"default=[\"rawgps\"]"`
	// How a gpx export is packaged. Ignored by other formats.
	GPX *gpxLayout `json:"gpxLayout" example:"single" openapi:"default=single"`
	// JSON shape of an owntracks export. Ignored by other formats.
	OwnTracks *ownTracksLayout `json:"owntracksLayout" example:"ocat" openapi:"default=ocat"`
}

func checkRange(from, to *time.Time, now time.Time, code string) error {
	switch {
	case from == nil || to == nil:
		return problem.BadRequest(code, "startTime and endTime are required")
	case from.After(now):
		return problem.BadRequest(code, "Start time cannot be in the future")
	case from.After(*to):
		return problem.BadRequest(code, "Start time must be before end time")
	}
	return nil
}

func (q *createRequest) request(now time.Time) (r Request, err error) {
	if err := checkRange(q.From, q.To, now, "INVALID_DATE_RANGE"); err != nil {
		return r, err
	}
	r = Request{Format: native, From: *q.From, To: *q.To, GPX: oneFile, OwnTracks: ocat, Types: []string{"rawgps"}}
	if q.Format != nil {
		r.Format = *q.Format
	}
	if q.GPX != nil {
		r.GPX = *q.GPX
	}
	if q.OwnTracks != nil {
		r.OwnTracks = *q.OwnTracks
	}
	if r.Format == debug {
		return r, problem.BadRequest("INVALID_EXPORT_REQUEST", "Debug exports are created with POST /api/v1/exports/debug").With(map[string]any{"field": "format"})
	}
	if r.Format != native || len(q.Types) == 0 {
		return r, nil
	}
	r.Types = nil
	var unknown []string
	for _, name := range q.Types {
		if !isDataType(name) {
			unknown = append(unknown, name)
		} else if !slices.Contains(r.Types, name) {
			r.Types = append(r.Types, name)
		}
	}
	if len(unknown) > 0 {
		return r, problem.BadRequest("INVALID_EXPORT_REQUEST", "Unknown data types: "+strings.Join(unknown, ", ")).With(map[string]any{"field": "dataTypes", "unknown": unknown})
	}
	return r, nil
}

//openapi:schema DebugExportRequest
type debugRequest struct {
	From          *time.Time `json:"startTime"`
	To            *time.Time `json:"endTime"`
	Latitude      *float64   `json:"latitudeShift"`
	Longitude     *float64   `json:"longitudeShift"`
	Timeline      bool       `json:"includeTimeline"`
	Configuration bool       `json:"includeConfiguration"`
	Description   *string    `json:"issueDescription"`
	Time          *time.Time `json:"issueTime"`
}

const maxDescription = 4000

func (q *debugRequest) request(now time.Time) (r Request, err error) {
	const code = "INVALID_DEBUG_EXPORT_REQUEST"
	if err := checkRange(q.From, q.To, now, code); err != nil {
		return r, err
	}
	switch {
	case q.Latitude == nil || q.Longitude == nil:
		return r, problem.BadRequest(code, "Latitude and longitude shift are required")
	case *q.Latitude != 0: // distances from west to east would be others, and so would be the timeline
		return r, problem.BadRequest(code, "Only a longitude shift is supported: latitudeShift must be 0, because shifting latitude changes distances and the timeline could not be reproduced")
	case q.Description != nil && utf8.RuneCountInString(*q.Description) > maxDescription:
		return r, problem.BadRequest(code, "Issue description cannot be longer than 4000 characters")
	}
	return Request{Format: debug, From: *q.From, To: *q.To, Types: []string{}, Debug: &debugOptions{shift: *q.Longitude, timeline: q.Timeline, configuration: q.Configuration, description: q.Description, time: q.Time}}, nil
}
