// Package logging writes the log, and lets administrators change how much is in it.
package logging

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

// level is that of the whole process. The usual one is Info.
var level slog.LevelVar

// Setup makes the log of the process: JSON for programs that collect it, or text for people.
func Setup(w io.Writer, json bool) { slog.SetDefault(slog.New(handler(w, json))) }

func handler(w io.Writer, json bool) slog.Handler {
	o := &slog.HandlerOptions{Level: &level, ReplaceAttr: readable}
	if json {
		return slog.NewJSONHandler(w, o)
	}
	return slog.NewTextHandler(w, o)
}

// readable writes a duration as 8.984s. In JSON it would be a number of nanoseconds.
func readable(_ []string, a slog.Attr) slog.Attr {
	if a.Value.Kind() == slog.KindDuration {
		took := a.Value.Duration()
		if took >= time.Millisecond {
			took = took.Round(time.Millisecond)
		}
		a.Value = slog.StringValue(took.String())
	}
	return a
}

// Status is what administrators see.
type Status struct {
	Configured string `json:"configuredLevel"` // or INHERIT for the usual level
	Effective  string `json:"effectiveLevel"`
	Source     string `json:"source"` // ADMIN, ENVIRONMENT or DEFAULT
}

// Level follows the setting system.logging.application-level.
type Level struct {
	settings *settings.Store

	mu     sync.Mutex
	status Status
	warned bool
}

const setting = "system.logging.application-level"

func NewLevel(values *settings.Store) *Level {
	return &Level{settings: values, status: Status{"INHERIT", "INFO", "DEFAULT"}}
}

// Status returns what is in force.
func (l *Level) Status() Status {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.status
}

// Changed is called when the setting may have changed. A value that means nothing changes nothing.
func (l *Level) Changed(ctx context.Context, _ string) error { return l.Update(ctx) }

func (l *Level) Update(ctx context.Context) error {
	v, err := l.settings.Get(ctx)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	name, source := strings.ToUpper(strings.TrimSpace(v.String(setting))), "ADMIN"
	if v.IsDefault(setting) {
		if source = "ENVIRONMENT"; name == "" || name == "INHERIT" {
			name, source = "INFO", "DEFAULT"
		}
	}
	var wanted slog.Level
	if err := wanted.UnmarshalText([]byte(name)); err != nil || strings.ContainsAny(name, "+-") {
		if !l.warned {
			slog.Warn("the log level is not valid and is ignored", "level", name)
		}
		l.warned = true
		return nil
	}
	l.warned = false
	level.Set(wanted)
	l.status = Status{name, name, source}
	if source == "DEFAULT" {
		l.status.Configured = "INHERIT"
	}
	return nil
}
