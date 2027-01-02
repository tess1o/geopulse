package openapi

import (
	"cmp"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

// New describes the endpoints. It needs the source of the backend. All that is missing or cannot be described is in the error.
func New(endpoints []web.Endpoint, version string) (*Document, error) {
	source, err := newSource()
	if err != nil {
		return nil, err
	}
	g := &generator{source: source, schemas: schemas{source: source, made: map[string]reflect.Type{}, promised: map[string]bool{}}}
	d := &Document{OpenAPI: "3.0.4", Servers: []server{{"http://localhost:8080"}}, routes: map[string]*described{}, mux: http.NewServeMux(),
		Info: info{"GeoPulse API", version, "REST API of GeoPulse, a self-hosted location timeline. Authentication, examples, and guides: https://geopulse.cc/docs/api/intro",
			contact{"tess1o", "kerriden1@gmail.com"}}}
	if d.problem, err = g.schemas.of(reflect.TypeFor[web.Problem]()); err != nil {
		return nil, err
	}
	var problems []error
	ids := map[string]bool{}
	for _, e := range endpoints {
		if e.ID == "" {
			d.Missing = append(d.Missing, e.Route)
			continue
		}
		o, err := g.describe(e)
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", e.Route, err))
			continue
		}
		if ids[e.ID] {
			problems = append(problems, fmt.Errorf("%s: another endpoint has the ID %s", e.Route, e.ID))
		}
		ids[e.ID] = true
		d.add(o)
	}
	slices.SortFunc(g.schemas.named, func(a, b entry[*Schema]) int { return cmp.Compare(a.name, b.name) })
	d.Components = components{g.schemas.named, securitySchemes}
	for name := range g.schemas.promised {
		if _, ok := g.schemas.named.get(name); !ok {
			problems = append(problems, fmt.Errorf("a field refers to the schema %s, which no type has", name))
		}
	}
	problems = append(problems, d.enrich())
	slices.SortFunc(d.Paths, func(a, b entry[*pathItem]) int { return cmp.Compare(a.name, b.name) })
	return d, errors.Join(problems...)
}

func (d *Document) add(o *described) {
	method, path, _ := strings.Cut(o.Route, " ")
	path = strings.ReplaceAll(path, "...}", "}")
	item, ok := d.Paths.get(path)
	if !ok {
		item = &pathItem{}
		d.Paths = append(d.Paths, entry[*pathItem]{path, item})
	}
	*map[string]**operation{"GET": &item.Get, "POST": &item.Post, "PUT": &item.Put, "PATCH": &item.Patch, "DELETE": &item.Delete}[method] = o.operation
	pattern := cmp.Or(o.Pattern, o.Route)
	d.routes[pattern] = o
	d.mux.Handle(pattern, http.NotFoundHandler())
}

type generator struct {
	source  *source
	schemas schemas
}

func (g *generator) describe(e web.Endpoint) (*described, error) {
	name, comment, err := g.source.function(e.Handler)
	if err != nil {
		return nil, err
	}
	summary, description, _ := strings.Cut(text(comment), "\n\n")
	if summary == "" || description == "" {
		return nil, fmt.Errorf("%s needs a comment with a summary, an empty line and a description", name)
	}
	d := &described{Endpoint: e, operation: &operation{Summary: summary, Description: description, Internal: e.Internal, ID: e.ID, Tags: []string{e.Tag}}}
	if err := g.input(d); err != nil {
		return nil, err
	}
	good := &response{Description: cmp.Or(directive("answer", comment), http.StatusText(e.Status))}
	switch {
	case e.Out == reflect.TypeFor[web.Raw]():
		if len(e.Media) == 0 {
			return nil, errors.New("web.Sends must say what a Raw answer is")
		}
		for _, m := range e.Media {
			schema := &Schema{Type: "string"}
			if m.Binary {
				schema.Format = "binary"
			}
			good.Content = append(good.Content, entry[media]{m.Type, media{Schema: schema}})
		}
	case e.Out != reflect.TypeFor[web.None]():
		if d.answer, err = g.schemas.of(e.Out); err != nil {
			return nil, err
		}
		if e.Out.Kind() == reflect.Pointer { // handlers return a pointer to have nothing in case of an error
			d.answer.null = false
		}
		good.Content = Map[media]{{"application/json", media{Schema: d.answer}}}
	}
	if _, ok := reflect.New(e.Out).Elem().Interface().(interface{ MayBeNothing() }); ok && !slices.ContainsFunc(e.Also, func(f web.Failure) bool { return f.Status == http.StatusNoContent }) {
		return nil, errors.New("web.Also(204, ...) must say when there is no content")
	}
	d.operation.respond(e.Status, good)
	for _, also := range e.Also {
		other := &response{Description: also.When}
		if also.Status != http.StatusNoContent {
			other.Content = good.Content
		}
		d.operation.respond(also.Status, other)
	}
	return d, nil
}

func (o *operation) respond(status int, r *response) {
	o.Responses = append(o.Responses, entry[*response]{strconv.Itoa(status), r})
}

// order is the one of the parameters.
var order = map[string]int{"path": 0, "query": 1, "header": 1}

var wildcard = regexp.MustCompile(`\{(\w+)(\.\.\.)?\}`)

// input adds the parameters and the body.
func (g *generator) input(d *described) (err error) {
	inPath, o := map[string]bool{}, d.operation
	for _, m := range wildcard.FindAllStringSubmatch(d.Route, -1) {
		inPath[m[1]] = true
	}
	addBody := func(t reflect.Type, contentType string) error {
		schema, err := g.schemas.of(t)
		if err != nil {
			return err
		}
		if contentType != "application/json" { // the fields of a form stand in the operation
			schema = new(*g.schemas.resolve(schema))
		}
		g.schemas.limit(g.schemas.resolve(schema), t)
		content := media{Schema: schema}
		if contentType == "multipart/form-data" {
			for _, p := range schema.Properties {
				if p.value.Ref != "" && g.schemas.resolve(p.value).Type == "object" {
					content.Encoding = map[string]part{p.name: {"application/json"}}
				}
			}
		}
		if content.Examples, err = g.examples(d.Endpoint); err != nil {
			return err
		}
		o.Body = &body{Map[media]{{contentType, content}}, true}
		return nil
	}
	switch in := reflect.New(d.In).Interface().(type) {
	case *web.None:
	case web.Input:
		web.Describe(in, func(p web.Parameter) {
			if err == nil {
				err = g.parameter(d, p, inPath, addBody)
			}
		})
		if checked, ok := in.(checked); ok && err == nil {
			g.limitParameters(o, checked.Validate)
		}
	default:
		err = addBody(d.In, "application/json")
	}
	if err == nil && len(inPath) > 0 {
		err = fmt.Errorf("nothing reads the parameters %v of the path", inPath)
	}
	if err == nil && o.Body != nil && strings.HasPrefix(d.Route, "GET ") {
		err = fmt.Errorf("%s would be the body of a GET request; does it need a method Read?", d.In)
	}
	slices.SortStableFunc(o.Parameters, func(a, b parameter) int { // those of the path first
		return cmp.Or(cmp.Compare(order[a.In], order[b.In]), cmp.Compare(a.Name, b.Name))
	})
	return err
}

func (g *generator) parameter(d *described, p web.Parameter, inPath map[string]bool, addBody func(reflect.Type, string) error) error {
	o := d.operation
	if p.Required {
		i := slices.IndexFunc(o.Parameters, func(q parameter) bool { return q.Name == p.Name })
		if i < 0 {
			return fmt.Errorf("the required parameter %s is not read", p.Name)
		}
		o.Parameters[i].Required = true
		return nil
	}
	of := reflect.TypeOf(p.Value).Elem()
	switch p.In {
	case "body":
		return addBody(of, "application/json")
	case "form":
		return addBody(of, p.Name)
	}
	schema, err := g.schemas.of(of)
	if err != nil {
		return err
	}
	described := parameter{Name: p.Name, In: p.In, Description: p.Description, Example: p.Example, Schema: schema}
	if p.In == "path" {
		described.Required = true
		if !inPath[p.Name] {
			return fmt.Errorf("the path has no {%s}", p.Name)
		}
		delete(inPath, p.Name)
	} else if usual := reflect.ValueOf(p.Value).Elem(); usual.Kind() != reflect.Pointer && (!usual.IsZero() || usual.Kind() != reflect.String && usual.Kind() != reflect.Struct && usual.Kind() != reflect.Slice) {
		described.Schema = g.schemas.more(schema)
		described.Schema.Default = usual.Interface()
	}
	o.Parameters = append(o.Parameters, described)
	return nil
}

func (g *generator) limitParameters(o *operation, check func(*problem.Check)) {
	all := &Schema{}
	for _, p := range o.Parameters {
		all.Properties = append(all.Properties, entry[*Schema]{p.Name, p.Schema})
	}
	g.schemas.apply(all, problem.Rules(check), true)
	for i, p := range o.Parameters {
		o.Parameters[i].Required = p.Required || slices.Contains(all.Required, p.Name)
	}
}

// examples reads the bodies that are too long for a comment: internal/PACKAGE/examples/OPERATION.NAME.json.
func (g *generator) examples(e web.Endpoint) (all Map[example], err error) {
	name, _, err := g.source.function(e.Handler)
	if err != nil {
		return nil, err
	}
	pkg, _, _ := strings.Cut(strings.TrimPrefix(name, module), ".")
	files, err := filepath.Glob(filepath.Join(g.source.root, pkg, "examples", e.ID+".*.json"))
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		if !jsontext.Value(text).IsValid() {
			return nil, fmt.Errorf("%s is no JSON", file)
		}
		named := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(file), e.ID+"."), ".json")
		all = append(all, entry[example]{named, example{jsontext.Value(text)}})
	}
	return all, err
}
