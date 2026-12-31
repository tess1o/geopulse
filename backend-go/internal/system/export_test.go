package system

import "time"

// ActivitySQL is what the overview of the administrators asks the database.
const ActivitySQL = activitySQL

// Pretend lets the backend be of another version, and what it knows about releases be older.
func (s *Service) Pretend(version string, older time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.version = version
	if s.latest != nil {
		s.latest.fetchedAt = s.latest.fetchedAt.Add(-older)
	}
}
