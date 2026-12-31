package auth

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/user"
)

// persona is a user everybody can sign in as in demo mode.
type persona struct {
	ID              string `json:"id"`
	Label           string `json:"label"`
	Detail          string `json:"detail"`
	Email           string `json:"email"`
	FullName        string `json:"fullName"`
	Timezone        string `json:"timezone"`
	DistanceUnit    string `json:"distanceUnit"`
	TemperatureUnit string `json:"temperatureUnit"`
	DateFormat      string `json:"dateFormat"`
	TimeFormat      string `json:"timeFormat"`
}

//go:embed demo-users.json
var demoUsers []byte

func personas() []persona {
	var file struct {
		Users []persona `json:"users"`
	}
	if err := json.Unmarshal(demoUsers, &file); err != nil {
		panic(err) // the file is part of the program
	}
	return file.Users
}

const demoPassword = "demo"

// CreateDemoUsers makes sure at the start that the demo users exist and are as they should be.
func (s *Service) CreateDemoUsers(ctx context.Context) error {
	for _, p := range s.demo {
		ui := map[string]any{"distanceUnit": p.DistanceUnit, "temperatureUnit": p.TemperatureUnit, "dateFormat": p.DateFormat, "timeFormat": p.TimeFormat}
		if err := s.users.Ensure(ctx, user.New{Email: p.Email, EmailVerified: true, FullName: &p.FullName, Timezone: p.Timezone, Password: demoPassword}, ui); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) findPersona(ctx context.Context, id string) (*user.User, error) {
	if !s.cfg.Demo.Enabled {
		return nil, problem.NotFound("DEMO_LOGIN_UNAVAILABLE", "Demo login is not available")
	}
	if id = strings.ToLower(strings.TrimSpace(id)); id == "" {
		return nil, problem.BadRequest("INVALID_DEMO_PERSONA", "Demo persona is required")
	}
	for _, p := range s.demo {
		if p.ID == id {
			if u, err := s.users.FindByEmail(ctx, p.Email); err != nil || u != nil {
				return u, err
			}
		}
	}
	return nil, problem.NotFound("DEMO_PERSONA_NOT_FOUND", "Demo persona is not available")
}
