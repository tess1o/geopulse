package logging

import (
	"bytes"
	"encoding/json/v2"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestDurationsAreReadable(t *testing.T) {
	for took, want := range map[time.Duration]string{
		8984 * time.Millisecond:                       "8.984s",
		203*time.Second + 910*time.Millisecond + 4321: "3m23.91s",
		131*time.Millisecond + 7*time.Microsecond:     "131ms",
		250 * time.Microsecond:                        "250µs",
		0:                                             "0s",
	} {
		var out bytes.Buffer
		slog.New(handler(&out, true)).Info("timeline rebuilt", "took", took, "points", 5, slog.Group("step", "took", took))
		var line struct {
			Took   string         `json:"took"`
			Points int            `json:"points"`
			Step   map[string]any `json:"step"`
			Time   time.Time      `json:"time"`
		}
		if err := json.Unmarshal(out.Bytes(), &line); err != nil {
			t.Fatalf("%v: %s", err, out.Bytes())
		}
		if line.Took != want || line.Step["took"] != want || line.Points != 5 || line.Time.IsZero() {
			t.Errorf("got %s", out.Bytes())
		}
		out.Reset()
		slog.New(handler(&out, false)).Info("timeline rebuilt", "took", took)
		if !strings.Contains(out.String(), "took="+want) {
			t.Errorf("got %s", out.String())
		}
	}
}
