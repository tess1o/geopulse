package app_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/openapi"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// undescribed is how many routes have no place in the documentation: older addresses of trackers and monitoring, metrics and MCP.
const undescribed = 13

func TestRoutesAreInTheSchema(t *testing.T) {
	t.Parallel()
	d, err := openapi.New(testkit.Start(t).Endpoints, "test")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Missing) != undescribed {
		t.Errorf("%d routes are not in the schema, want %d", len(d.Missing), undescribed)
	}
	for _, write := range []func() ([]byte, error){d.JSON, d.YAML} {
		if text, err := write(); err != nil || !strings.Contains(string(text), "GeofenceResource_getRules") {
			t.Errorf("the schema has no rules: %v", err)
		}
	}
}

func TestTheSchemaIsAlwaysTheSame(t *testing.T) {
	t.Parallel()
	endpoints, first := testkit.Start(t).Endpoints, ""
	for range 10 { // checks may go through a map, whose order changes
		d, err := openapi.New(endpoints, "test")
		if err != nil {
			t.Fatal(err)
		}
		text, err := d.JSON()
		if err != nil {
			t.Fatal(err)
		}
		if first == "" {
			first = string(text)
		} else if string(text) != first {
			t.Fatal("the same code gives another file")
		}
	}
}

func TestAnswersThatDoNotFitTheSchemaAreFound(t *testing.T) {
	t.Parallel()
	d, err := openapi.New(testkit.Start(t).Endpoints, "test")
	if err != nil {
		t.Fatal(err)
	}
	const subject, count = `{"userId":"6f1c1b7e-3f0b-4c1e-9d59-0d2f6a1b2c3d","displayName":"A"}`, "/api/v1/geofences/events/unread-count"
	rule := func(change ...string) string {
		text := `[{"id":1,"name":"Home","ownerUserId":"6f1c1b7e-3f0b-4c1e-9d59-0d2f6a1b2c3d","subjects":[` + subject + `],"northEastLat":1.5,"northEastLon":1,"southWestLat":1,"southWestLon":1,"monitorEnter":true,
			"monitorLeave":true,"cooldownSeconds":0,"enterTemplateId":null,"leaveTemplateId":3,"status":"ACTIVE","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z"}]`
		return strings.NewReplacer(change...).Replace(text)
	}
	const rules = "/api/v1/geofences/rules/"
	for name, c := range map[string]struct {
		method, path string
		status       int
		body, want   string // part of the error, or "" when it fits
	}{
		"right":                 {"GET", count, 200, `{"count":3}`, ""},
		"all fields":            {"GET", rules, 200, rule(), ""},
		"unknown endpoint":      {"GET", "/api/v1/nothing", 200, `7`, ""},
		"field too many":        {"GET", count, 200, `{"count":3,"more":1}`, ".more is not in the schema"},
		"field missing":         {"GET", count, 200, `{}`, ".count is missing"},
		"another type":          {"GET", count, 200, `{"count":"3"}`, ".count is 3, not integer"},
		"fraction":              {"GET", count, 200, `{"count":3.5}`, "not integer"},
		"null":                  {"GET", rules, 200, rule(`"Home"`, `null`), "[0].name is <nil>"},
		"value of no enum":      {"GET", rules, 200, rule(`ACTIVE`, `ASLEEP`), "[0].status is ASLEEP"},
		"no time":               {"GET", rules, 200, rule(`2026-01-01T00:00:00Z`, `yesterday`), "[0].createdAt is yesterday"},
		"deep inside":           {"GET", rules, 200, rule(`"A"`, `1`), "[0].subjects[0].displayName is 1"},
		"unknown status":        {"GET", count, 202, `{}`, "status 202 is not in the schema"},
		"content without need":  {"DELETE", rules + "1", 204, `{}`, "has no content in the schema"},
		"error of another kind": {"GET", count, 500, `{}`, ""},
	} {
		err := d.Check(c.method, c.path, c.status, "application/json;charset=UTF-8", []byte(c.body))
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
	if err := d.Check(http.MethodGet, count, 200, "text/html", nil); err == nil {
		t.Error("another content type was accepted")
	}
}
