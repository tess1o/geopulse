package favorite

import (
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

func invalid(detail string) *problem.Error { return problem.BadRequest("INVALID_FAVORITE", detail) }

func errNotFound() error { return problem.NotFound("FAVORITE_NOT_FOUND", "Favorite not found") }

func errHistoryNotFound() error {
	return problem.NotFound("FAVORITE_NOT_FOUND", "Favorite history not found")
}

func errAccessDenied() error {
	return problem.Forbidden("FAVORITE_ACCESS_DENIED", "Not authorized to change this favorite")
}

func errHistoryChanged(id uuid.UUID, expected, current int64) error {
	return problem.Conflict("FAVORITE_HISTORY_CHANGED",
		"This place's history was changed since it was loaded. Review the current history and try again.").
		With(map[string]any{"historyId": id, "expectedRevision": expected, "revision": current})
}

func errWrongLocation(detail string) error {
	return invalid(detail).With(map[string]any{"reason": "WRONG_LOCATION_KIND"})
}

func errPeriodOrder() error {
	return problem.BadRequest("FAVORITE_PERIOD_INVALID", "The start must be before the end").
		With(map[string]any{"reason": "START_NOT_BEFORE_END"})
}

func errOutsidePeriod(v *Version) error {
	return periodError(problem.BadRequest, "FAVORITE_PERIOD_INVALID", "DATE_OUTSIDE_VERSION", "The date must fall inside the period of '"+v.Name+"'", v, nil)
}

func errNotEnded(v *Version) error {
	return periodError(problem.BadRequest, "FAVORITE_PERIOD_INVALID", "NOT_ENDED", "'"+v.Name+"' has not ended", v, nil)
}

func errStillApplies(v *Version) error {
	return periodError(problem.BadRequest, "FAVORITE_PERIOD_INVALID", "BEFORE_END", "'"+v.Name+"' still applies then; choose a date from its end on", v, nil)
}

func errNothingToUndo(v *Version) error {
	return periodError(problem.BadRequest, "FAVORITE_PERIOD_INVALID", "NO_PREVIOUS_VERSION",
		"'"+v.Name+"' does not take over from another version, so there is no change to undo", v, nil)
}

func errOtherApplies(v, other *Version) error {
	return periodError(problem.Conflict, "FAVORITE_PERIOD_CONFLICT", "LATER_VERSION", "'"+other.Name+"' applies then", v, other)
}

func errOverlap(earlier, later *Version) error {
	return periodError(problem.Conflict, "FAVORITE_PERIOD_CONFLICT", "OVERLAP", "'"+earlier.Name+"' and '"+later.Name+"' would both apply at the same time", earlier, later)
}

// periodError has what clients need to say it in their own words: the reason, the versions and their periods.
func periodError(kind func(code, detail string) *problem.Error, code, reason, detail string, v, other *Version) error {
	parameters := map[string]any{"reason": reason, "favoriteId": v.ID, "name": v.Name}
	add := func(name string, at *time.Time) {
		if at != nil {
			parameters[name] = at.UTC()
		}
	}
	add("validFrom", v.ValidFrom)
	add("validUntil", v.ValidUntil)
	if other != nil {
		parameters["otherFavoriteId"], parameters["otherName"] = other.ID, other.Name
		add("otherValidFrom", other.ValidFrom)
		add("otherValidUntil", other.ValidUntil)
	}
	return kind(code, detail).With(parameters)
}
