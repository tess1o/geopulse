// Package zone finds time zones by the names users have stored.
package zone

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"
	_ "time/tzdata" // the image has no time zones
)

var offset = regexp.MustCompile(`^(?:UTC|GMT|UT)?([+-])(\d{1,2})(?::?([0-5]\d))?$`)

const maxOffset = 18 * 3600

// Load knows names like Europe/Kyiv and, as Java does, offsets like +02:00 or UTC+2.
func Load(name string) (*time.Location, error) {
	if name == "" || name == "Local" {
		return nil, errors.New("not a time zone")
	}
	if name == "Z" {
		return time.UTC, nil
	}
	m := offset.FindStringSubmatch(name)
	if m == nil {
		return time.LoadLocation(name)
	}
	hours, _ := strconv.Atoi(m[2])
	minutes, _ := strconv.Atoi(m[3]) // 0 when there are none
	seconds := hours*3600 + minutes*60
	if seconds > maxOffset {
		return nil, errors.New("offset is too large")
	}
	if m[1] == "-" {
		seconds = -seconds
	}
	return time.FixedZone(name, seconds), nil
}

// OrUTC is Load for places where UTC will do when nobody knows the zone of a user.
func OrUTC(name string) *time.Location {
	location, err := Load(name)
	if err != nil {
		return time.UTC
	}
	return location
}

// ForPostgres names a location for AT TIME ZONE. PostgreSQL reads the sign of an offset the other way round: UTC-05:30 is east of Greenwich.
func ForPostgres(location *time.Location) string {
	if !offset.MatchString(location.String()) {
		return location.String()
	}
	_, seconds := time.Time{}.In(location).Zone()
	sign := '-'
	if seconds < 0 {
		sign, seconds = '+', -seconds
	}
	return fmt.Sprintf("UTC%c%02d:%02d", sign, seconds/3600, seconds/60%60)
}
