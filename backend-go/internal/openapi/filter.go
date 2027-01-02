package openapi

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

// This file does what GeoPulseOpenApiFilter does in Java: it enriches what the code says with what is the same for all endpoints.

const (
	unauthorized    = "Authentication is required or the provided credentials are invalid."
	forbidden       = "The authenticated user does not have permission to access this resource."
	forbiddenIngest = "The API token lacks the `gps:ingest` scope (`API_TOKEN_SCOPE_REQUIRED`), no GPS source is connected to it (`GPS_SOURCE_NOT_CONNECTED`), " +
		"or its GPS source is disabled (`GPS_SOURCE_DISABLED`)."
	internal = "**Internal:** Used by the GeoPulse web app. Not part of the documented API and can change without notice."
)

// access is the line at the end of each description.
var access = map[web.Access]string{
	web.ForEverybody:     "**Access:** Public. No authentication required.",
	web.ForUsers:         "**Access:** Any signed-in user, with a session or an API token.",
	web.ForAdmins:        "**Access:** Administrators only.",
	web.ForAdminsAndDemo: "**Access:** Administrators only. In demo mode, the demo account can also call this read-only endpoint.",
}

const (
	accessSource      = "**Access:** Credentials of a GPS source configured in GeoPulse, not a session or API token."
	accessSourceOrAPI = "**Access:** The token of a GPS source configured in GeoPulse, or a personal API token with the `gps:ingest` scope."
	accessShare       = "**Access:** Anyone with the share link, using the link's access token. No GeoPulse account needed."
)

func (d *Document) enrich() error {
	if problem, ok := d.Components.Schemas.get(strings.TrimPrefix(d.problem.Ref, reference)); ok {
		problem.Additional = true // clients must expect more
	}
	var problems []error
	used := map[string]bool{}
	for _, o := range d.routes {
		used[o.Tag] = true
		if !slices.ContainsFunc(catalog, func(g group) bool { return slices.ContainsFunc(g.tags, func(t tag) bool { return t.Name == o.Tag }) }) {
			problems = append(problems, fmt.Errorf("%s: the tag %q is not in the catalog", o.Route, o.Tag))
		}
		for _, p := range o.operation.Parameters {
			if p.Description == "" {
				problems = append(problems, fmt.Errorf("%s: the parameter %s has no description", o.Route, p.Name))
			}
		}
		d.addAccess(o)
		d.addErrors(o)
		slices.SortStableFunc(o.operation.Responses, func(a, b entry[*response]) int { return cmp.Compare(a.name, b.name) })
	}
	d.addTags(used)
	return errors.Join(problems...)
}

// addAccess says who may call an endpoint: for programs, for readers, and with the usual answers to everybody else.
func (d *Document) addAccess(o *described) {
	line, denied := access[o.Access], forbidden
	if o.Access != web.ForEverybody {
		o.operation.Security = []map[string][]string{{"bearerAuth": {}}, {"apiKey": {}}}
	}
	for _, c := range o.Credentials {
		switch c {
		case web.APIToken:
			o.operation.Security = append(o.operation.Security, map[string][]string{"bearerAuth": {}}, map[string][]string{"apiKey": {}})
			line, denied = accessSourceOrAPI, forbiddenIngest
			continue
		case web.ShareLinkToken:
			line = accessShare
		default:
			line = accessSource
		}
		denied = ""
		o.operation.Security = append(o.operation.Security, map[string][]string{c: {}})
	}
	if o.Internal {
		o.operation.Description += "\n\n" + internal
	}
	o.operation.Description += "\n\n" + line
	if len(o.operation.Security) > 0 {
		o.operation.respond(http.StatusUnauthorized, &response{Description: unauthorized})
		if denied != "" {
			o.operation.respond(http.StatusForbidden, &response{Description: denied})
		}
	}
}

// addErrors adds those of the route, and the one for a body that is wrong.
func (d *Document) addErrors(o *described) {
	for _, f := range o.Failures {
		failure := &response{f.When, Map[media]{{"application/problem+json", media{Schema: d.problem}}}}
		if same, ok := o.operation.Responses.get(strconv.Itoa(f.Status)); ok { // a text of its own for 401 or 403
			*same = *failure
			continue
		}
		o.operation.respond(f.Status, failure)
	}
	if _, ok := o.operation.Responses.get("400"); o.operation.Body != nil && !ok {
		o.operation.respond(http.StatusBadRequest, &response{Description: http.StatusText(http.StatusBadRequest)})
	}
}

// addTags puts the tags that are used into the order of the catalog.
func (d *Document) addTags(used map[string]bool) {
	for _, g := range catalog {
		named := tagGroup{Name: g.name}
		for _, t := range g.tags {
			if used[t.Name] {
				named.Tags = append(named.Tags, t.Name)
				d.Tags = append(d.Tags, t)
			}
		}
		if len(named.Tags) > 0 {
			d.Groups = append(d.Groups, named)
		}
	}
}
