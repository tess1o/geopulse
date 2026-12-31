package generation

import (
	"context"
	"time"
)

// restart is where a rebuild takes up an existing timeline: at the beginning of a stay that is not affected.
//
// Starting there with a clean detector would not always give the same result as rebuilding everything. If the user came
// by a trip that began when they left the stay before, the detector must see that trip again to find the arrival at the
// same point. So detection then starts with the trip (replay), and what lies before the restart is thrown away.
type restart struct {
	from       Micros
	stayEnd    Micros // the end of that stay so far; 0 when the rebuild does not start at a known stay
	stayReason Reason // why that stay begins

	replayFrom   Micros // 0: no replay
	replayReason Reason
}

// date is when the rebuild starts, for the summary of the job.
func (r *restart) date() string {
	if r.from == 0 {
		return "all"
	}
	return r.from.Time().UTC().Format(time.DateOnly)
}

type storedStay struct {
	Start, End  Micros
	StartReason *storedReason
	EndReason   *storedReason
}

func (t *Session) findRestart(ctx context.Context, affected Micros, twoStays bool) (restart, error) {
	if !twoStays {
		stay, err := t.stayBefore(ctx, affected, untouched)
		if err != nil || stay == nil {
			return restart{}, err
		}
		return restart{from: stay.Start, stayReason: stay.StartReason.reason()}, nil
	}
	stay, err := t.stayBefore(ctx, affected, "")
	if err != nil || stay == nil {
		return restart{}, err
	}
	if stay, err = t.stayBefore(ctx, stay.Start, untouched); err != nil || stay == nil {
		return restart{}, err
	}
	r := restart{from: stay.Start, stayEnd: stay.End, stayReason: stay.StartReason.reason()}

	earlier, err := t.stayBefore(ctx, stay.Start, "")
	if err != nil || earlier == nil || earlier.EndReason.reason().Code != "MOVED_AWAY" {
		return r, err
	}
	trip, err := t.tripBetween(ctx, earlier.Start, stay.Start)
	if err != nil || trip == nil {
		return r, err
	}
	switch trip.Reason.reason().Code {
	case "LEFT_STAY":
		r.replayFrom = trip.Start
	case "CONTINUITY":
		// This trip starts at the last point of the stay; the detector's began at the next one.
		r.replayFrom = trip.Start + 1
	default:
		return r, nil
	}
	r.replayReason = Reason{"LEFT_STAY", earlier.EndReason.reason().Params}
	return r, nil
}

// keepStay makes sure that the stay the rebuild started from still begins at the same time and for the same reason. It
// returns lost when there is no such stay any more.
func (r *restart) keepStay(events []*Event) (result []*Event, lost bool) {
	if r.stayEnd != 0 {
		first := -1
		for i := range events {
			if events[i].Kind == Stay {
				first = i
			}
			if events[i].Kind != Trip {
				break
			}
		}
		if first >= 0 {
			stay := events[first]
			if stay.Start >= r.stayEnd {
				return events, true
			}
			if stay.Start > r.from {
				stay.Start = r.from
				events = events[first:]
			}
		}
	}
	if r.stayReason.Code != "" {
		for i := range events {
			if events[i].Kind == Stay && events[i].Start == r.from {
				events[i].Explanation.Start = r.stayReason
				break
			}
		}
	}
	return events, false
}
