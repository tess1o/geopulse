package backup

import (
	"os"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/apprise"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

func message(key, text string) *problem.Message {
	return &problem.Message{Key: key, Parameters: map[string]any{}, Fallback: text}
}

// Status is what administrators see while a backup or a restore is going on, and afterwards.
type Status struct {
	OperationID        *string          `json:"operationId"`
	StagingDatabase    *string          `json:"stagingDatabase"`
	PreviousDatabase   *string          `json:"previousDatabase"`
	State              *State           `json:"state"` // of a restore
	RestartRequired    bool             `json:"restartRequired"`
	BackupRunning      bool             `json:"backupRunning"`
	RestoreRunning     bool             `json:"restoreRunning"`
	RestoreRequired    bool             `json:"restoreRequired"`
	EnvironmentBlocked bool             `json:"environmentBlocked"`
	Status             string           `json:"status"`
	Operation          *string          `json:"operation"`
	FileName           *string          `json:"fileName"`
	SizeBytes          *int64           `json:"sizeBytes"`
	BytesWritten       *int64           `json:"bytesWritten"`
	Transfer           *string          `json:"downloadTransfer"`
	Transferred        *int64           `json:"downloadTransferredBytes"`
	Phase              *string          `json:"phase"`
	Message            *problem.Message `json:"message"`
	Progress           *int             `json:"progressPercent"`
	StartedAt          *time.Time       `json:"startedAt"`
	CompletedAt        *time.Time       `json:"completedAt"`
	Error              *string          `json:"error"`
}

// status is that of the restore, unless a backup came later.
func (s *Service) status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last.BackupRunning && s.output != "" {
		if info, err := os.Stat(s.output); err == nil {
			s.last.BytesWritten = new(info.Size())
		}
	}
	r := s.restore
	if r == nil || s.last.BackupRunning {
		return s.last
	}
	updated, _ := time.Parse(time.RFC3339, r.UpdatedAt) // checked when it was read
	if !r.active() && s.last.CompletedAt != nil && !s.last.CompletedAt.Before(updated) {
		return s.last
	}
	started, _ := time.Parse(time.RFC3339, r.StartedAt)
	name := strings.ToLower(string(r.State))
	st := Status{OperationID: &r.OperationID, StagingDatabase: r.StagingDatabase, PreviousDatabase: r.PreviousDatabase, State: new(r.State), RestartRequired: r.in(swapped),
		RestoreRunning: r.in(preparing, activating, swapped), RestoreRequired: r.in(activationFailed), EnvironmentBlocked: r.blocks(), Status: name, Operation: new("restore"),
		FileName: &r.FileName, Phase: new(strings.ReplaceAll(strings.ToLower(r.Phase), "_", "-")), Progress: new(r.Progress), Message: message("restore."+name, states[r.State].text),
		StartedAt: &started, Error: r.Error}
	if r.in(completed) {
		st.CompletedAt = &updated
	}
	return st
}

// maintenanceStatus is what everybody may know.
type maintenanceStatus struct {
	State           string           `json:"state"`
	Blocked         bool             `json:"blocked"`
	Warning         bool             `json:"warning"` // changes made now will be lost
	Restarting      bool             `json:"restarting"`
	Message         *problem.Message `json:"message"`
	BackupCreatedAt string           `json:"backupCreatedAt"`
	CompletedAt     string           `json:"completedAt"`
}

func (s *Service) maintenanceStatus() maintenanceStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.restore
	if r == nil {
		return maintenanceStatus{State: "IDLE", Message: message("maintenance.idle", "GeoPulse is available.")}
	}
	st := maintenanceStatus{State: string(r.State), Blocked: r.blocks(), Warning: r.in(preparing), Restarting: r.in(swapped),
		Message: message("maintenance."+strings.ToLower(string(r.State)), states[r.State].text)}
	if r.BackupCreatedAt != nil {
		st.BackupCreatedAt = *r.BackupCreatedAt
	}
	if r.in(completed) {
		st.CompletedAt = r.UpdatedAt
	}
	return st
}

// Config are the settings of backups. The password is only accepted, and never shown.
type Config struct {
	Password           *string      `json:"password"`
	PasswordConfigured bool         `json:"passwordConfigured"`
	Scheduled          bool         `json:"scheduledEnabled"`
	Cron               string       `json:"scheduledCron"`
	Path               string       `json:"localPath"`
	Keep               int          `json:"retentionCount"`
	TimeoutMinutes     int          `json:"operationTimeoutMinutes"`
	MaxAgeDays         int          `json:"healthMaxAgeDays"`
	Apprise            bool         `json:"healthAppriseEnabled"`
	Mode               apprise.Mode `json:"healthAppriseRoutingMode"`
	Destination        string       `json:"healthAppriseDestination"`
	ConfigKey          string       `json:"healthAppriseConfigKey"`
	Tag                string       `json:"healthAppriseTag"`
}
