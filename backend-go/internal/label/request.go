package label

import (
	"regexp"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

//openapi:schema CreateTimelineLabelDto
type labelRequest struct {
	Name         string     `json:"name" example:"Summer vacation"`
	StartTime    *time.Time `json:"startTime" example:"2025-07-01T00:00:00Z"`
	EndTime      time.Time  `json:"endTime" example:"2025-07-14T23:59:59Z"`
	Color        *string    `json:"color" example:"#f59e0b"`
	ShowAsPreset *bool      `json:"showAsPreset" example:"true"`
}

var color = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

func (q *labelRequest) Validate(c *problem.Check) {
	c.NotBlank("name", q.Name, "Label name cannot be empty")
	c.MaxLength("name", q.Name, 100, "Label name cannot exceed 100 characters")
	c.Given("startTime", q.StartTime != nil, "Start time is required")
	c.Pattern("color", q.Color, color, "Color must be a valid hex color code (e.g., #FF6B6B)")
}

func (q *labelRequest) values() Values {
	return Values{q.Name, *q.StartTime, q.EndTime, q.Color, q.ShowAsPreset}
}

//openapi:schema UpdateTimelineLabelDto
type updateLabel labelRequest

func (q *updateLabel) Validate(c *problem.Check) {
	(*labelRequest)(q).Validate(c)
}
