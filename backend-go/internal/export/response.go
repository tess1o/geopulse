package export

import (
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

//openapi:schema ExportJobResponse
type response struct {
	ID        uuid.UUID        `json:"exportJobId"`
	Format    Format           `json:"format"`
	Status    status           `json:"status" openapi:"as=string"`
	Progress  int              `json:"progress"`
	Message   *problem.Message `json:"progressMessage,omitzero"`
	CreatedAt time.Time        `json:"createdAt"`
	EndedAt   *time.Time       `json:"completedAt,omitzero"`
	URL       string           `json:"downloadUrl,omitzero"`
	ExpiresAt time.Time        `json:"expiresAt,omitzero"`
	Types     []string         `json:"dataTypes"`
	From      time.Time        `json:"startTime"`
	To        time.Time        `json:"endTime"`
	Size      int64            `json:"fileSizeBytes"`
	Error     *problem.Message `json:"error,omitzero"`
}

//openapi:schema SliceResponseExportJobResponse
type slice struct {
	Items   []response `json:"items"`
	Page    int        `json:"page"`
	Size    int        `json:"size"`
	HasNext bool       `json:"hasNext"`
}

func (j *job) response(lifetime time.Duration) response {
	j.mu.Lock()
	defer j.mu.Unlock()
	r := response{ID: j.id, Format: j.Format, Status: j.state, Progress: j.progress, Message: j.message, CreatedAt: j.createdAt, EndedAt: j.ended, Types: j.Types, From: j.From.UTC(), To: j.To.UTC()}
	if j.failure != "" {
		r.Error = &problem.Message{Key: "export.error.failed", Parameters: map[string]any{}, Fallback: j.failure}
	}
	if j.file != nil {
		r.URL, r.ExpiresAt, r.Size = "/api/v1/exports/"+j.id.String()+"/content", j.createdAt.Add(lifetime), j.file.size
	}
	return r
}

// ready returns the file, or nil when there is none.
func (j *job) ready() *file {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.file
}
