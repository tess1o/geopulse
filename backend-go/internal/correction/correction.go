// Package correction lets users change their timeline by hand: fill a time, edit, merge or remove an event, and undo it.
//
// A correction is stored as one or more edits (generation.Edit) with the same group ID. The group is what is undone,
// restored or replaced. Saving never changes the timeline itself: it asks for a rebuild, which applies the edits.
package correction

import (
	"cmp"
	"encoding/json/jsontext"
	"slices"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// Micros is short for the time type of the timeline.
type Micros = generation.Micros

// ops are the operations of the API and the stored kinds of edits.
var ops = map[string]generation.EditKind{
	"PLACE_STAY": generation.ForceStay, "PLACE_TRIP": generation.ForceTrip, "CLEAR": generation.RemoveEvent,
	"RESIZE": generation.SetTimes, "SET_PLACE": generation.SetPlace, "SET_TRIP_TYPE": generation.SetMovementType,
	"SET_LABEL": generation.SetVisitName, "SET_ROUTE": generation.SetRoute, "MERGE": generation.Merge,
}

func opOf(kind generation.EditKind) string {
	if kind == generation.SplitStay {
		return "PLACE_STAY"
	}
	for op, k := range ops {
		if k == kind {
			return op
		}
	}
	return ""
}

// Correction is an edit as clients see it.
type Correction struct {
	ID                int64                    `json:"id"`
	GroupID           uuid.UUID                `json:"groupId"`
	Seq               int64                    `json:"seq"`
	Op                string                   `json:"op" db:"-"`
	AnchorStart       Micros                   `json:"anchorStart"`
	AnchorEnd         Micros                   `json:"anchorEnd"`
	AffectedFrom      Micros                   `json:"affectedFrom"`
	AffectedTo        Micros                   `json:"affectedTo"`
	PayloadVersion    int                      `json:"payloadVersion"`
	Payload           generation.Payload       `json:"payload"`
	BeforeValues      *generation.BeforeValues `json:"beforeValues"`
	Status            string                   `json:"status"` // IN_EFFECT, UNDONE or REPLACED
	Applied           bool                     `json:"applied"`
	Target            jsontext.Value           `json:"target"`
	Effects           jsontext.Value           `json:"effects"`
	ReplacedByGroupID *uuid.UUID               `json:"replacedByGroupId"`
	CreatedAt         time.Time                `json:"createdAt"`
	UpdatedAt         time.Time                `json:"updatedAt"`
	Kind              generation.EditKind      `json:"-"`
}

func invalid(detail string) error { return problem.BadRequest("INVALID_TIMELINE_REQUEST", detail) }

func conflict(detail string, parameters map[string]any) error {
	return problem.Conflict("TIMELINE_EDIT_CONFLICT", detail).With(parameters)
}

func notFound() error {
	return problem.NotFound("TIMELINE_EDIT_NOT_FOUND", "Correction not found or access denied")
}

func stale() error {
	return problem.Conflict("TIMELINE_PREVIEW_STALE", "The timeline changed since it was reviewed. Review the change again.")
}

// explain turns errors of the timeline into answers.
func explain(err error) error {
	if err, ok := err.(generation.InvalidEdit); ok {
		return invalid(string(err))
	}
	if err == generation.ErrBusy {
		return problem.Conflict("TIMELINE_REGENERATION_IN_PROGRESS", "Timeline update in progress. Try again when it finishes.")
	}
	return err
}

func minimum[E any](items []E, value func(E) Micros) Micros {
	return value(slices.MinFunc(items, func(a, b E) int { return cmp.Compare(value(a), value(b)) }))
}

func maximum[E any](items []E, value func(E) Micros) Micros {
	return value(slices.MaxFunc(items, func(a, b E) int { return cmp.Compare(value(a), value(b)) }))
}
