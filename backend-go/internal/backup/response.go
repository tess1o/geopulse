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

//openapi:schema AdminBackupStatusDto
type Status struct {
	OperationID        *string `json:"operationId"`
	StagingDatabase    *string `json:"stagingDatabase"`
	PreviousDatabase   *string `json:"previousDatabase"`
	State              *State  `json:"state" openapi:"as=string"` // of a restore
	RestartRequired    bool    `json:"restartRequired"`
	BackupRunning      bool    `json:"backupRunning"`
	RestoreRunning     bool    `json:"restoreRunning"`
	RestoreRequired    bool    `json:"restoreRequired"`
	EnvironmentBlocked bool    `json:"environmentBlocked"`
	Status             string  `json:"status"`
	Operation          *string `json:"operation"`
	FileName           *string `json:"fileName"`
	SizeBytes          *int64  `json:"sizeBytes"`
	// Bytes written to the archive while a backup is running.
	BytesWritten *int64 `json:"bytesWritten"`
	// Browser download transfer state after the archive is built: running, completed, or failed.
	Transfer *string `json:"downloadTransfer"`
	// Bytes streamed to the browser for the current download transfer.
	Transferred *int64           `json:"downloadTransferredBytes"`
	Phase       *string          `json:"phase"`
	Message     *problem.Message `json:"message"`
	Progress    *int             `json:"progressPercent"`
	StartedAt   *time.Time       `json:"startedAt"`
	CompletedAt *time.Time       `json:"completedAt"`
	Error       *string          `json:"error"`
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

//openapi:schema MaintenanceStatusDto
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

//openapi:schema AdminBackupConfigDto
type Config struct {
	Password           *string      `json:"password" example:"a-long-backup-passphrase" openapi:"writeOnly"`
	PasswordConfigured bool         `json:"passwordConfigured" example:"true"`
	Scheduled          bool         `json:"scheduledEnabled" example:"true"`
	Cron               string       `json:"scheduledCron" example:"0 0 3 * * ?"`
	Path               string       `json:"localPath" example:"/data/geopulse-backups"`
	Keep               int          `json:"retentionCount" example:"7"`
	TimeoutMinutes     int          `json:"operationTimeoutMinutes" example:"120"`
	MaxAgeDays         int          `json:"healthMaxAgeDays" example:"2"`
	Apprise            bool         `json:"healthAppriseEnabled" example:"false"`
	Mode               apprise.Mode `json:"healthAppriseRoutingMode" example:"URLS"`
	Destination        string       `json:"healthAppriseDestination" example:"tgram://bottoken/ChatID"`
	ConfigKey          string       `json:"healthAppriseConfigKey" example:"geopulse"`
	Tag                string       `json:"healthAppriseTag" example:"admins"`
}
