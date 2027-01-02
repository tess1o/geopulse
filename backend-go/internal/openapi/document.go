// Package openapi makes the OpenAPI schema from the code. It is not part of the server, and works in two steps like the build of the Java backend:
//
//   - New describes what the code says: the routes and types of the handlers (web.API), the checks of requests (problem.Rules) and the comments.
//   - enrich (filter.go) adds what is the same everywhere, like GeoPulseOpenApiFilter: tags and their groups, security, who may call, usual errors.
//
// The comment above a handler is the summary, and after an empty line the description. The comment above a field is its description, and notes for developers
// stand behind it. "//openapi:schema Name" names a type, "//openapi:answer Text" says what an endpoint answers. ARCHITECTURE.md has the rest.
package openapi

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"slices"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type Document struct {
	OpenAPI    string                `json:"openapi"`
	Info       info                  `json:"info"`
	Servers    []server              `json:"servers"`
	Tags       []tag                 `json:"tags"`
	Groups     []tagGroup            `json:"x-tagGroups"`
	Paths      Map[*pathItem]        `json:"paths"`
	Components components            `json:"components"`
	Missing    []string              `json:"-"` // routes that are not registered with web.API
	routes     map[string]*described // by "GET /path/{id}"
	problem    *Schema
	mux        *http.ServeMux // finds the route of an address, see Check
}

type info struct {
	Title       string  `json:"title"`
	Version     string  `json:"version"`
	Description string  `json:"description"`
	Contact     contact `json:"contact"`
}

type contact struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type server struct {
	URL string `json:"url"`
}

type tag struct {
	Name        string `json:"name"`
	DisplayName string `json:"x-displayName,omitzero"`
	Description string `json:"description"`
}

type tagGroup struct {
	Name string   `json:"name"`
	Tags []string `json:"tags"`
}

type pathItem struct {
	Get    *operation `json:"get,omitzero"`
	Post   *operation `json:"post,omitzero"`
	Put    *operation `json:"put,omitzero"`
	Patch  *operation `json:"patch,omitzero"`
	Delete *operation `json:"delete,omitzero"`
}

type operation struct {
	Summary     string                `json:"summary"`
	Description string                `json:"description"`
	Internal    bool                  `json:"x-internal,omitzero"`
	ID          string                `json:"operationId"`
	Tags        []string              `json:"tags"`
	Parameters  []parameter           `json:"parameters,omitempty"`
	Body        *body                 `json:"requestBody,omitzero"`
	Responses   Map[*response]        `json:"responses"`
	Security    []map[string][]string `json:"security,omitempty"`
}

type parameter struct {
	Name        string  `json:"name"`
	In          string  `json:"in"`
	Description string  `json:"description"`
	Required    bool    `json:"required,omitzero"`
	Example     any     `json:"example,omitzero"`
	Schema      *Schema `json:"schema"`
}

type body struct {
	Content  Map[media] `json:"content"`
	Required bool       `json:"required"`
}

type response struct {
	Description string     `json:"description"`
	Content     Map[media] `json:"content,omitempty"`
}

type media struct {
	Schema   *Schema         `json:"schema,omitzero"`
	Examples Map[example]    `json:"examples,omitempty"`
	Encoding map[string]part `json:"encoding,omitempty"`
}

type example struct {
	Value any `json:"value"`
}

type part struct {
	ContentType string `json:"contentType"`
}

// described is an endpoint with its part of the document.
type described struct {
	web.Endpoint
	operation *operation
	answer    *Schema // also where the document does not say it, see undescribed
}

type components struct {
	Schemas         Map[*Schema]      `json:"schemas"`
	SecuritySchemes map[string]scheme `json:"securitySchemes"`
}

type scheme struct {
	Type        string `json:"type"`
	Scheme      string `json:"scheme,omitzero"`
	In          string `json:"in,omitzero"`
	Name        string `json:"name,omitzero"`
	Description string `json:"description"`
}

// Schema is the part of JSON Schema that is needed.
type Schema struct {
	Ref              string       `json:"$ref,omitzero"`
	AllOf            []*Schema    `json:"allOf,omitempty"` // one reference, which says more here than a bare one can
	Type             string       `json:"type,omitzero"`
	Format           string       `json:"format,omitzero"`
	Description      string       `json:"description,omitzero"`
	Nullable         bool         `json:"nullable,omitzero"`
	Enum             []string     `json:"enum,omitempty"`
	Default          any          `json:"default,omitzero"`
	Example          any          `json:"example,omitzero"`
	Pattern          string       `json:"pattern,omitzero"`
	MinLength        *int         `json:"minLength,omitzero"`
	MaxLength        *int         `json:"maxLength,omitzero"`
	Minimum          *float64     `json:"minimum,omitzero"`
	ExclusiveMinimum bool         `json:"exclusiveMinimum,omitzero"`
	Maximum          *float64     `json:"maximum,omitzero"`
	MinItems         *int         `json:"minItems,omitzero"`
	MaxItems         *int         `json:"maxItems,omitzero"`
	Items            *Schema      `json:"items,omitzero"`
	Required         []string     `json:"required,omitempty"`
	Properties       Map[*Schema] `json:"properties,omitempty"`
	Additional       any          `json:"additionalProperties,omitzero"` // a *Schema, or true
	WriteOnly        bool         `json:"writeOnly,omitzero"`
	UniqueItems      bool         `json:"uniqueItems,omitzero"`

	// What the code knows, but the document does not say, as in Java. Check uses it.
	always []string     // fields an answer always has
	null   bool         // the value may be null
	hidden Map[*Schema] // fields of a type with the directive opaque
}

// Map is a JSON object that keeps its order.
type Map[T any] []entry[T]

type entry[T any] struct {
	name  string
	value T
}

func (m Map[T]) get(name string) (v T, ok bool) {
	for _, e := range m {
		if e.name == name {
			return e.value, true
		}
	}
	return v, false
}

func (m Map[T]) index(name string) int {
	return slices.IndexFunc(m, func(e entry[T]) bool { return e.name == name })
}

func (m Map[T]) MarshalJSONTo(out *jsontext.Encoder) error {
	if err := out.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, e := range m {
		if err := out.WriteToken(jsontext.String(e.name)); err != nil {
			return err
		}
		if err := json.MarshalEncode(out, e.value); err != nil {
			return err
		}
	}
	return out.WriteToken(jsontext.EndObject)
}

// JSON returns the document as a file.
func (d *Document) JSON() ([]byte, error) {
	text, err := json.Marshal(d, json.Deterministic(true), jsontext.WithIndent("  "))
	return append(text, '\n'), err
}
