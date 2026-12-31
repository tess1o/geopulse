package label

import (
	"regexp"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

type labelRequest struct {
	Name         string     `json:"name"`
	StartTime    *time.Time `json:"startTime"`
	EndTime      time.Time  `json:"endTime"`
	Color        *string    `json:"color"`
	ShowAsPreset *bool      `json:"showAsPreset"`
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
