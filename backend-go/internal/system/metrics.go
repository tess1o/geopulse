package system

import (
	"context"
	"runtime"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/memory"
)

// counts are how much there is in the database. Counting takes a while, so it is done regularly and not when somebody looks.
type counts struct {
	totals
	users []userCounts
}

// Count updates the numbers for the metrics.
func (s *Service) Count(ctx context.Context) error {
	t, err := store{s.db}.totals(ctx)
	if err != nil {
		return err
	}
	users, err := store{s.db}.perUser(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counts = &counts{*t, users}
	return nil
}

type add = func(name, help string, value float64, labels ...string)

func (s *Service) readCounts(add add) {
	s.mu.Lock()
	c := s.counts
	s.mu.Unlock()
	if c == nil || !s.cfg.Enabled {
		return
	}
	// each shows the numbers of all users, their sum, and the average of those who have any
	each := func(total, ofUser, average, what string, value func(*userCounts) int64) (with int64) {
		var sum int64
		for i := range c.users {
			n := value(&c.users[i])
			if sum += n; n > 0 {
				with++
			}
			add(ofUser, "Total number of "+what+" for this user", float64(n), "user", c.users[i].Email)
		}
		add(total, "Total number of "+what+" for all users", float64(sum))
		if average != "" {
			add(average, "Average number of "+what+" per user (among users with any)", float64(sum/max(with, 1)))
		}
		return with
	}
	if s.cfg.Points {
		each("gps_points_total", "gps_points_per_user_total", "gps_avg_points_per_user", "GPS points", func(u *userCounts) int64 { return u.Points })
		var latest int64
		for _, u := range c.users {
			var at int64
			if u.LatestPoint != nil {
				at = u.LatestPoint.Unix()
			}
			latest = max(latest, at)
			add("gps_last_timestamp_per_user", "Unix timestamp of last GPS point for this user", float64(at), "user", u.Email)
		}
		add("gps_last_timestamp", "Unix timestamp of the last GPS point received", float64(latest))
		add("gps_points_last_24h", "Number of GPS points added in the last 24 hours", float64(c.PointsDay))
	}
	if s.cfg.Favorites {
		each("favorite_locations_total", "favorite_locations_per_user_total", "favorite_locations_avg_per_user", "Favorite Locations", func(u *userCounts) int64 { return u.Favorites })
	}
	if s.cfg.Timeline {
		each("timeline_stays_total", "timeline_stays_per_user_total", "", "Timeline stays", func(u *userCounts) int64 { return u.Stays })
		each("timeline_trips_total", "timeline_trips_per_user_total", "", "Timeline trips", func(u *userCounts) int64 { return u.Trips })
		each("timeline_data_gaps_total", "timeline_data_gaps_per_user_total", "", "Timeline data gaps", func(u *userCounts) int64 { return u.Gaps })
	}
	if s.cfg.Users {
		var with int64
		for _, u := range c.users {
			if u.Points > 0 {
				with++
			}
		}
		add("users_total", "Total number of users", float64(len(c.users)))
		add("users_active_last_24h", "Number of users with GPS points in last 24 hours", float64(c.ActiveDay))
		add("users_active_last_7d", "Number of users with GPS points in last 7 days", float64(c.ActiveWeek))
		add("users_with_gps_data", "Number of users who have at least one GPS point", float64(with))
	}
	if s.cfg.Geocoding {
		add("reverse_geocoding_total", "Total number of reverse geocoding cache entries", float64(c.Addresses))
	}
}

var started = time.Now()

// readProcess is about the process and its database connections. What only a Java machine has is left out.
func (s *Service) readProcess(add add) {
	pool := s.db.Stat()
	add("agroal_active_count", "Connections to the database in use", float64(pool.AcquiredConns()))
	add("agroal_idle_count", "Open connections to the database that are not in use", float64(pool.IdleConns()))
	add("agroal_max_used_count", "Most connections to the database there may be", float64(pool.MaxConns()))
	add("process_uptime_seconds", "How long the process runs", time.Since(started).Seconds())
	add("go_goroutines", "Number of goroutines", float64(runtime.NumGoroutine()))
	add("system_cpu_count", "Number of processors", float64(runtime.NumCPU()))
	if s.cfg.Enabled && s.cfg.Memory {
		resident, virtual := memory.Process()
		add("process_resident_memory_bytes", "Resident memory of the process", float64(resident))
		add("process_virtual_memory_bytes", "Virtual memory of the process", float64(virtual))
	}
	if usage, ok := memory.CPU(); ok {
		add("system_cpu_usage", "Part of all processors that is in use, from 0 to 1", usage)
	}
}
