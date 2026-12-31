package place

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"uuid"
)

// File is a table of all visits for spreadsheet programs. Times are in the time zone of the user.
type File struct {
	Name  string
	Write func(io.Writer) error
}

var columns = []string{"Location Name", "Latitude", "Longitude", "Visit Date", "Visit Time", "End Date", "End Time", "Duration (hours)", "Duration (formatted)", "Day of Week"}

var (
	notInPlaceFile  = regexp.MustCompile(`[^a-zA-Z0-9]`)
	notInRegionFile = regexp.MustCompile(`[^a-zA-Z0-9._-]`)
)

// Export prepares the file. The files of places and of regions write durations and days in different ways, as in Java.
func (s *Service) Export(ctx context.Context, userID uuid.UUID, where Where, sortBy string, ascending bool) (*File, error) {
	db := store{s.db, userID}
	name, duration, day := "", spokenDuration, time.Weekday.String
	if where.Kind == City || where.Kind == Country {
		total, err := db.count(ctx, where)
		if err != nil {
			return nil, err
		}
		if total == 0 {
			return nil, where.errNoVisits()
		}
		name = string(where.Kind) + "_" + notInRegionFile.ReplaceAllString(where.Name, "_")
		duration, day = clockDuration, func(d time.Weekday) string { return strings.ToUpper(d.String()) }
	} else {
		p, err := db.place(ctx, where)
		if err != nil {
			return nil, err
		}
		if p == nil {
			return nil, errPlaceNotFound()
		}
		name = strings.ToLower(notInPlaceFile.ReplaceAllString(p.Name, "_"))
	}
	local, err := timezone(ctx, db)
	if err != nil {
		return nil, err
	}
	write := func(w io.Writer) error {
		out := csv.NewWriter(w)
		if err := out.Write(columns); err != nil {
			return err
		}
		err := db.eachVisit(ctx, where, sortBy, ascending, func(v *Visit) error {
			start := v.Timestamp.In(local)
			end := start.Add(time.Duration(v.StayDuration) * time.Second)
			return out.Write([]string{v.LocationName, degrees(v.Latitude), degrees(v.Longitude), start.Format(time.DateOnly), start.Format(time.TimeOnly),
				end.Format(time.DateOnly), end.Format(time.TimeOnly), hours(v.StayDuration), duration(v.StayDuration), day(start.Weekday())})
		})
		if err != nil {
			return err
		}
		out.Flush()
		return out.Error()
	}
	return &File{name + "_visits_" + time.Now().In(local).Format(time.DateOnly) + ".csv", write}, nil
}

func degrees(v float64) string { return strconv.FormatFloat(math.Round(v*1e6)/1e6, 'f', 6, 64) }

// hours rounds half up. As a float64 many of these numbers would be a little less than the half.
func hours(seconds int64) string {
	hundredths := (seconds*100 + 1800) / 3600
	return fmt.Sprintf("%d.%02d", hundredths/100, hundredths%100)
}

func clockDuration(seconds int64) string {
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds%3600/60, seconds%60)
}

// spokenDuration has the two largest units, like 2h 5m.
func spokenDuration(seconds int64) string {
	const minute, hour, day = 60, 3600, 86400
	switch {
	case seconds < minute:
		return fmt.Sprintf("%ds", seconds)
	case seconds < hour:
		return fmt.Sprintf("%dm", seconds/minute)
	case seconds < day:
		return twoUnits(seconds/hour, "h", seconds%hour/minute, "m")
	}
	return twoUnits(seconds/day, "d", seconds%day/hour, "h")
}

func twoUnits(large int64, largeUnit string, small int64, smallUnit string) string {
	text := strconv.FormatInt(large, 10) + largeUnit
	if small > 0 {
		text += " " + strconv.FormatInt(small, 10) + smallUnit
	}
	return text
}
