package geofence

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/apprise"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type ruleID struct{ ID int64 }

func (q *ruleID) Read(p *web.Parameters) { p.Path("ruleId", &q.ID, "Geofence rule ID.") }

type updateRule struct {
	ruleID
	Body updateRuleRequest
}

func (q *updateRule) Read(p *web.Parameters) {
	q.ruleID.Read(p)
	p.Body(&q.Body)
}

type ruleFields struct {
	Name          *string      `json:"name" example:"Office"`
	Subjects      []*uuid.UUID `json:"subjectUserIds"`
	North         *float64     `json:"northEastLat" example:"50.452"`
	East          *float64     `json:"northEastLon" example:"30.526"`
	South         *float64     `json:"southWestLat" example:"50.449"`
	West          *float64     `json:"southWestLon" example:"30.521"`
	Enter         *bool        `json:"monitorEnter" example:"true"`
	Leave         *bool        `json:"monitorLeave" example:"true"`
	Cooldown      *int         `json:"cooldownSeconds" example:"600"`
	EnterTemplate *int64       `json:"enterTemplateId" example:"3"`
	LeaveTemplate *int64       `json:"leaveTemplateId" example:"4"`
}

func (q *ruleFields) check(c *problem.Check) {
	c.Length("name", q.Name, 0, 120, "size must be between 0 and 120")
	for i, id := range q.Subjects {
		c.Given("subjectUserIds["+strconv.Itoa(i)+"].<list element>", id != nil, "must not be null")
	}
	for field, value := range map[string]*float64{"northEastLat": q.North, "southWestLat": q.South} {
		c.BetweenWith(field, value, -90, 90, "must be greater than or equal to -90.0", "must be less than or equal to 90.0")
	}
	for field, value := range map[string]*float64{"northEastLon": q.East, "southWestLon": q.West} {
		c.BetweenWith(field, value, -180, 180, "must be greater than or equal to -180.0", "must be less than or equal to 180.0")
	}
	c.Range("cooldownSeconds", q.Cooldown, 0, 1<<31-1, "must be greater than or equal to 0", "")
}

func (q *ruleFields) values() RuleValues {
	v := RuleValues{North: q.North, East: q.East, South: q.South, West: q.West, Enter: q.Enter, Leave: q.Leave, Cooldown: q.Cooldown, EnterTemplate: q.EnterTemplate, LeaveTemplate: q.LeaveTemplate}
	if q.Name != nil {
		v.Name = new(strings.TrimSpace(*q.Name))
	}
	if q.Subjects != nil {
		v.Subjects = []uuid.UUID{}
		for _, id := range q.Subjects {
			if !slices.Contains(v.Subjects, *id) {
				v.Subjects = append(v.Subjects, *id)
			}
		}
	}
	return v
}

//openapi:schema CreateGeofenceRuleRequest
type createRuleRequest struct{ ruleFields }

func (q *createRuleRequest) Validate(c *problem.Check) {
	name := ""
	if q.Name != nil {
		name = *q.Name
	}
	c.NotBlank("name", name, "must not be blank")
	c.NotEmpty("subjectUserIds", len(q.Subjects), "must not be empty")
	for field, given := range map[string]bool{"northEastLat": q.North != nil, "northEastLon": q.East != nil, "southWestLat": q.South != nil, "southWestLon": q.West != nil,
		"monitorEnter": q.Enter != nil, "monitorLeave": q.Leave != nil, "cooldownSeconds": q.Cooldown != nil} {
		c.Given(field, given, "must not be null")
	}
	q.check(c)
}

//openapi:schema UpdateGeofenceRuleRequest
type updateRuleRequest struct {
	ruleFields
	Status *RuleStatus `json:"status" example:"ACTIVE"`
}

func (q *updateRuleRequest) Validate(c *problem.Check) { q.check(c) }

func (q *updateRuleRequest) values() RuleValues {
	v := q.ruleFields.values()
	v.Status = q.Status
	return v
}

type templateID struct{ ID int64 }

func (q *templateID) Read(p *web.Parameters) {
	p.Path("templateId", &q.ID, "Notification template ID.")
}

type updateTemplate struct {
	templateID
	Body updateTemplateRequest
}

func (q *updateTemplate) Read(p *web.Parameters) {
	q.templateID.Read(p)
	p.Body(&q.Body)
}

type templateFields struct {
	Name        *string       `json:"name" example:"Telegram alert"`
	Destination *string       `json:"destination" example:"tgram://bottoken/ChatID"`
	Mode        *apprise.Mode `json:"externalRoutingMode" example:"URLS"`
	ConfigKey   *string       `json:"appriseConfigKey" example:"geopulse"`
	Tag         *string       `json:"appriseTag" example:"family"`
	Title       *string       `json:"titleTemplate" example:"Geofence Alert: {{geofenceName}}"`
	Body        *string       `json:"bodyTemplate" example:"{{subjectName}} {{eventVerb}} {{geofenceName}} at {{timestamp}}"`
	ForEnter    *bool         `json:"defaultForEnter" example:"true"`
	ForLeave    *bool         `json:"defaultForLeave" example:"false"`
	Enabled     *bool         `json:"enabled" example:"true"`
	InApp       *bool         `json:"sendInApp" example:"true"`
}

func (q *templateFields) values() TemplateValues {
	return TemplateValues{Name: q.Name, Destination: q.Destination, ConfigKey: q.ConfigKey, Tag: q.Tag, Title: q.Title, Body: q.Body, Mode: q.Mode,
		ForEnter: q.ForEnter, ForLeave: q.ForLeave, Enabled: q.Enabled, InApp: q.InApp}
}

//openapi:schema CreateNotificationTemplateRequest
type createTemplateRequest struct{ templateFields }

func (q *createTemplateRequest) Validate(c *problem.Check) {
	name := ""
	if q.Name != nil {
		name = *q.Name
	}
	c.NotBlank("name", name, "must not be blank")
	c.Length("name", q.Name, 0, 120, "size must be between 0 and 120")
	for field, given := range map[string]bool{"defaultForEnter": q.ForEnter != nil, "defaultForLeave": q.ForLeave != nil, "enabled": q.Enabled != nil, "sendInApp": q.InApp != nil} {
		c.Given(field, given, "must not be null")
	}
}

//openapi:schema UpdateNotificationTemplateRequest
type updateTemplateRequest struct{ templateFields }

func (q *updateTemplateRequest) Validate(c *problem.Check) {
	c.Length("name", q.Name, 0, 120, "size must be between 0 and 120")
}

//openapi:schema AppriseTestRequest
type tryRequest struct {
	Destination string       `json:"destination"`
	Mode        apprise.Mode `json:"externalRoutingMode"`
	ConfigKey   string       `json:"appriseConfigKey"`
	Tag         string       `json:"appriseTag"`
	Title       string       `json:"title"`
	Body        string       `json:"body"`
}

func (q *tryRequest) route() apprise.Route {
	return apprise.Route{Mode: q.Mode, URLs: q.Destination, ConfigKey: q.ConfigKey, Tag: q.Tag}
}

func errSearch(detail string) error { return problem.BadRequest("INVALID_GEOFENCE_QUERY", detail) }

var sortColumns = map[string]string{"": "occurred_at", "time": "occurred_at", "occurredat": "occurred_at", "subject": "subject_display_name",
	"subjectdisplayname": "subject_display_name", "event": "event_type", "eventtype": "event_type"}

type eventID struct{ ID int64 }

func (q *eventID) Read(p *web.Parameters) { p.Path("eventId", &q.ID, "Geofence event ID.") }

type eventsQuery struct {
	Page, Size        int
	After             *int64
	Kinds, Subjects   string // separated by commas
	From, To          string
	SortBy, Direction string
	Unread            bool
}

func (q *eventsQuery) Read(p *web.Parameters) {
	q.Size, q.SortBy, q.Direction = 25, "occurredAt", "desc"
	p.Query("page", &q.Page, "Page number, starting at 0.")
	p.Query("size", &q.Size, "Page size, up to 200. Defaults to 25.")
	p.Query("afterId", &q.After, "Only events with an `id` greater than this, oldest first.", 1520)
	p.Query("eventTypes", &q.Kinds, "Comma-separated event types: `ENTER`, `LEAVE`.", "ENTER")
	p.Query("subjectUserIds", &q.Subjects, "Comma-separated user IDs of the people the events are about.")
	p.Query("from", &q.From, "Only events at or after this ISO-8601 instant.")
	p.Query("to", &q.To, "Only events at or before this ISO-8601 instant.")
	p.Query("sortBy", &q.SortBy, "Sort field: `occurredAt` (default), `subjectDisplayName`, or `eventType`.")
	p.Query("sortDirection", &q.Direction, "Sort direction: `asc` or `desc`. Defaults to `desc`.")
	p.Query("unreadOnly", &q.Unread, "Return only events not marked as seen. Defaults to `false`.")
}

func (q *eventsQuery) search() (s *Search, err error) {
	const mostEvents = 200
	s = &Search{Page: max(q.Page, 0), Size: min(max(q.Size, 1), mostEvents), After: q.After, Ascending: strings.EqualFold(q.Direction, "asc"), Unread: q.Unread}
	if s.From, err = instant("dateFrom", q.From); err != nil {
		return nil, err
	}
	if s.To, err = instant("dateTo", q.To); err != nil {
		return nil, err
	}
	for text := range strings.SplitSeq(q.Subjects, ",") {
		if text = strings.TrimSpace(text); text == "" {
			continue
		}
		id, err := uuid.Parse(text)
		if err != nil {
			return nil, errSearch("Invalid UUID in subjectUserIds filter")
		}
		s.Subjects = append(s.Subjects, id)
	}
	for text := range strings.SplitSeq(q.Kinds, ",") {
		switch kind := Kind(strings.ToUpper(strings.TrimSpace(text))); kind {
		case "":
		case enter, leave:
			s.Kinds = append(s.Kinds, kind)
		default:
			return nil, errSearch("Invalid eventTypes filter. Supported values: ENTER, LEAVE")
		}
	}
	if s.From != nil && s.To != nil && s.From.After(*s.To) {
		return nil, errSearch("dateFrom must be before or equal to dateTo")
	}
	column, ok := sortColumns[strings.ToLower(strings.TrimSpace(q.SortBy))]
	if !ok {
		return nil, errSearch("Unsupported sortBy value. Supported values: occurredAt, subjectDisplayName, eventType.")
	}
	s.SortBy = column
	return s, nil
}

// instant returns nil for a blank text.
func instant(name, text string) (*time.Time, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	at, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return nil, errSearch("Invalid " + name + " value. Expected ISO-8601 instant")
	}
	return &at, nil
}
