package openapi

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

const (
	unauthorized = "Authentication is required or the provided credentials are invalid."
	forbidden    = "The authenticated user does not have permission to access this resource."
	internal     = "**Internal:** Used by the GeoPulse web app. Not part of the documented API and can change without notice."
)

var access = map[web.Access]string{
	web.ForEverybody:     "**Access:** Public. No authentication required.",
	web.ForUsers:         "**Access:** Any signed-in user, with a session or an API token.",
	web.ForAdmins:        "**Access:** Administrators only.",
	web.ForAdminsAndDemo: "**Access:** Administrators only. In demo mode, the demo account can also call this read-only endpoint.",
}

// New describes the endpoints. It needs the source of the backend. All that is missing or cannot be described is in the error.
func New(endpoints []web.Endpoint, version string) (*Document, error) {
	source, err := newSource()
	if err != nil {
		return nil, err
	}
	g := &generator{source: source, schemas: schemas{source: source, made: map[string]made{}}}
	d := &Document{OpenAPI: "3.0.4", Servers: []server{{"http://localhost:8080"}}, routes: map[string]*operation{}, mux: http.NewServeMux(),
		Info: info{"GeoPulse API", version, "REST API of GeoPulse, a self-hosted location timeline. Authentication, examples, and guides: https://geopulse.cc/docs/api/intro",
			contact{"tess1o", "kerriden1@gmail.com"}}}
	if g.problem, err = g.schemas.of(reflect.TypeFor[web.Problem](), true); err != nil {
		return nil, err
	}
	var problems []error
	ids, tags := map[string]bool{}, map[string]bool{}
	for _, e := range endpoints {
		if e.ID == "" {
			d.Missing = append(d.Missing, e.Route)
			continue
		}
		o, err := g.operation(&e)
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", e.Route, err))
			continue
		}
		if ids[o.ID] {
			problems = append(problems, fmt.Errorf("%s: another endpoint has the ID %s", e.Route, o.ID))
		}
		if !slices.ContainsFunc(catalog, func(g group) bool { return slices.ContainsFunc(g.tags, func(t tag) bool { return t.Name == e.Tag }) }) {
			problems = append(problems, fmt.Errorf("%s: the tag %q is not in the catalog", e.Route, e.Tag))
		}
		ids[o.ID], tags[e.Tag] = true, true
		method, path, _ := strings.Cut(e.Route, " ")
		path = strings.ReplaceAll(path, "...}", "}")
		d.add(method, path, o)
		d.routes[e.Route] = o
		d.mux.Handle(e.Route, http.NotFoundHandler())
	}
	for _, g := range catalog {
		used := tagGroup{Name: g.name}
		for _, t := range g.tags {
			if tags[t.Name] {
				used.Tags = append(used.Tags, t.Name)
				d.Tags = append(d.Tags, t)
			}
		}
		if len(used.Tags) > 0 {
			d.Groups = append(d.Groups, used)
		}
	}
	byName := func(a, b entry[*Schema]) int { return cmp.Compare(a.name, b.name) }
	slices.SortFunc(g.schemas.named, byName)
	slices.SortFunc(d.Paths, func(a, b entry[*pathItem]) int { return cmp.Compare(a.name, b.name) })
	d.Components = components{g.schemas.named, securitySchemes}
	return d, errors.Join(problems...)
}

func (d *Document) add(method, path string, o *operation) {
	item, ok := d.Paths.get(path)
	if !ok {
		item = &pathItem{}
		d.Paths = append(d.Paths, entry[*pathItem]{path, item})
	}
	*map[string]**operation{"GET": &item.Get, "POST": &item.Post, "PUT": &item.Put, "PATCH": &item.Patch, "DELETE": &item.Delete}[method] = o
}

type generator struct {
	source  *source
	schemas schemas
	problem *Schema
}

func (g *generator) operation(e *web.Endpoint) (*operation, error) {
	name, comment, err := g.source.function(e.Handler)
	if err != nil {
		return nil, err
	}
	summary, description, _ := strings.Cut(text(comment), "\n\n")
	if summary == "" || description == "" {
		return nil, fmt.Errorf("%s needs a comment with a summary, an empty line and a description", name)
	}
	if e.Internal {
		description += "\n\n" + internal
	}
	o := &operation{Summary: summary, Description: description + "\n\n" + access[e.Access], Internal: e.Internal, ID: e.ID, Tags: []string{e.Tag}}

	failures := map[int]string{}
	if err := g.input(o, e, failures); err != nil {
		return nil, err
	}
	if e.Access != web.ForEverybody {
		o.Security = []map[string][]string{{"bearerAuth": {}}, {"apiKey": {}}}
		failures[http.StatusUnauthorized], failures[http.StatusForbidden] = unauthorized, forbidden
	}
	for _, f := range e.Failures {
		failures[f.Status] = f.When
	}
	good := &response{Description: cmp.Or(directive("answer", comment), http.StatusText(e.Status))}
	if e.Out != reflect.TypeFor[web.None]() {
		schema, err := g.schemas.of(e.Out, true)
		if err != nil {
			return nil, err
		}
		if e.Out.Kind() == reflect.Pointer { // handlers return a pointer to have nothing in case of an error
			schema, err = g.schemas.of(e.Out.Elem(), true)
			if err != nil {
				return nil, err
			}
		}
		good.Content = Map[media]{{"application/json", media{schema}}}
	}
	o.Responses = append(o.Responses, entry[*response]{strconv.Itoa(e.Status), good})
	for status, when := range failures {
		o.Responses = append(o.Responses, entry[*response]{strconv.Itoa(status), &response{when, Map[media]{{"application/problem+json", media{g.problem}}}}})
	}
	slices.SortFunc(o.Responses, func(a, b entry[*response]) int { return cmp.Compare(a.name, b.name) })
	return o, nil
}

var wildcard = regexp.MustCompile(`\{(\w+)(\.\.\.)?\}`)

// input adds the parameters and the body, and the errors that follow from them.
func (g *generator) input(o *operation, e *web.Endpoint, failures map[int]string) (err error) {
	inPath := map[string]bool{}
	for _, m := range wildcard.FindAllStringSubmatch(e.Route, -1) {
		inPath[m[1]] = true
	}
	addBody := func(t reflect.Type) error {
		schema, err := g.schemas.of(t, false)
		if err != nil {
			return err
		}
		g.schemas.limit(g.schemas.resolve(schema), t)
		o.Body = &body{Map[media]{{"application/json", media{schema}}}, true}
		failures[http.StatusBadRequest] = http.StatusText(http.StatusBadRequest)
		return nil
	}
	switch in := reflect.New(e.In).Interface().(type) {
	case *web.None:
	case web.Input:
		web.Describe(in, func(p web.Parameter) {
			if err != nil {
				return
			}
			of := reflect.TypeOf(p.Value).Elem()
			if p.In == "body" {
				err = addBody(of)
				return
			}
			if p.Description == "" {
				err = fmt.Errorf("the parameter %s has no description", p.Name)
				return
			}
			var schema *Schema
			if schema, err = g.schemas.of(of, false); err != nil {
				return
			}
			described := parameter{Name: p.Name, In: p.In, Description: p.Description, Example: p.Example, Schema: schema}
			if p.In == "path" {
				described.Required = true
				if !inPath[p.Name] {
					err = fmt.Errorf("the path has no {%s}", p.Name)
				}
				delete(inPath, p.Name)
				if of.Kind() != reflect.String {
					failures[http.StatusNotFound] = http.StatusText(http.StatusNotFound)
				}
			} else if usual := reflect.ValueOf(p.Value).Elem(); usual.Kind() != reflect.Pointer && (!usual.IsZero() || usual.Kind() != reflect.String) {
				schema.Default = usual.Interface()
			}
			o.Parameters = append(o.Parameters, described)
		})
	default:
		err = addBody(e.In)
	}
	if err == nil && len(inPath) > 0 {
		err = fmt.Errorf("nothing reads the parameters %v of the path", inPath)
	}
	if err == nil && o.Body != nil && strings.HasPrefix(e.Route, "GET ") {
		err = fmt.Errorf("%s would be the body of a GET request; does it need a method Read?", e.In)
	}
	slices.SortFunc(o.Parameters, func(a, b parameter) int { return cmp.Or(cmp.Compare(a.In, b.In), cmp.Compare(a.Name, b.Name)) })
	return err
}
