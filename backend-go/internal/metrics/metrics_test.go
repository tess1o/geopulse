package metrics

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestTheFormat(t *testing.T) {
	r := NewRegistry()
	r.Add("runs_total", 2, "result", "success")
	r.Add("runs_total", 1, "result", `a "b"\`)
	r.Add("runs_total", 0, "result", "never")
	r.Set("depth", 3)
	r.Set("depth", 1.5)
	r.Since("work_seconds", time.Now().Add(-2*time.Second), "stage", "x")
	r.Read(func(add func(string, string, float64, ...string)) { add("users_total", "How many", 7) })
	var text strings.Builder
	if err := r.Write(&text); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# HELP users_total How many\n# TYPE users_total gauge\nusers_total 7\n", "# TYPE runs_total counter\n", `runs_total{result="success"} 2`,
		`runs_total{result="a \"b\"\\"} 1`, "depth 1.5\n", `work_seconds_bucket{stage="x",le="1"} 0`, `work_seconds_bucket{stage="x",le="2.5"} 1`, `work_seconds_bucket{stage="x",le="+Inf"} 1`,
		`work_seconds_count{stage="x"} 1`, "# TYPE work_seconds_max gauge", `work_seconds_max{stage="x"} 2.`} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("%q is missing in\n%s", want, text.String())
		}
	}
	if strings.Contains(text.String(), "never") {
		t.Error("nothing was counted, but it is shown")
	}
	for line := range strings.Lines(text.String()) {
		if !strings.HasPrefix(line, "#") && !regexp.MustCompile(`^[a-z_]+(\{.*\})? \S+\n$`).MatchString(line) {
			t.Errorf("not in the format: %q", line)
		}
	}
	var none *Registry
	none.Add("x", 1)
	none.Set("x", 1)
	none.Since("x", time.Now())
}
