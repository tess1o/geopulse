package web

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"net/http"
	"reflect"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// API registers the endpoints of one subject. The types of a handler say what it needs and what it answers, so the OpenAPI schema can be made from them
// (package openapi).
//
// What a handler needs is None, parameters (an Input), or else the JSON body of the request. What it answers is sent as JSON with status 200, unless it is None
// (no content, 204), Maybe, Raw (a file or picture) or With (JSON with headers, cookies or another status).
type API struct {
	router *Router
	tag    string
}

// API begins a group of endpoints, which have this tag in the schema.
func (router *Router) API(tag string) API { return API{router, tag} }

// None is for handlers that need nothing or answer nothing.
type None struct{}

// Raw is an answer that is not JSON. It is called with the headers still open. The route says with Sends what it is.
type Raw func(http.ResponseWriter) error

// With is a JSON answer with more than that. All but the body may be left out.
type With[T any] struct {
	Body   T
	Status int                       // instead of that of the route, which names it with Also
	Before func(http.ResponseWriter) // sets headers and cookies
}

// SchemaOf lets package openapi describe the body. Every type that writes or reads its own JSON has this method and returns a value of a type that looks
// the same in JSON.
func (With[T]) SchemaOf() any { return *new(T) }

func (a With[T]) send(w http.ResponseWriter, status int) error {
	if a.Before != nil {
		a.Before(w)
	}
	if a.Status != 0 {
		status = a.Status
	}
	return answer(w, status, a.Body)
}

// Maybe is a JSON answer, or 204 without content when Value is nil.
type Maybe[T any] struct{ Value *T }

func (Maybe[T]) SchemaOf() any { return *new(T) }

func (m Maybe[T]) send(w http.ResponseWriter, status int) error {
	if m.Value == nil {
		return NoContent(w)
	}
	return answer(w, status, m.Value)
}

func (Maybe[T]) MayBeNothing() {}

// OrEmpty is like Maybe for endpoints that answer with status 200 and an empty body when there is nothing.
type OrEmpty[T any] struct{ Value *T }

func (OrEmpty[T]) SchemaOf() any { return *new(T) }

func (o OrEmpty[T]) send(w http.ResponseWriter, status int) error {
	if o.Value == nil {
		w.WriteHeader(status)
		return nil
	}
	return answer(w, status, o.Value)
}

func (OrEmpty[T]) MayBeEmpty() {}

// JSONFile is a JSON answer that browsers save as a file, and that people can read.
type JSONFile[T any] struct {
	Name string
	Body T
}

func (JSONFile[T]) SchemaOf() any { return *new(T) }

func (f JSONFile[T]) send(w http.ResponseWriter, _ int) error {
	return WriteFile(w, f.Name, "application/json; charset=utf-8", func(out io.Writer) error { return json.MarshalWrite(out, f.Body, jsontext.WithIndent("  ")) })
}

type sender interface {
	send(w http.ResponseWriter, status int) error
}

// JSON is a value that is JSON already, such as a column of the database, and passed on without decoding it. It looks like a T.
type JSON[T any] jsontext.Value

func (JSON[T]) SchemaOf() any { return *new(T) }

func (j JSON[T]) MarshalJSONTo(out *jsontext.Encoder) error {
	if j == nil {
		return out.WriteToken(jsontext.Null)
	}
	return out.WriteValue(jsontext.Value(j))
}

func (j *JSON[T]) UnmarshalJSONFrom(in *jsontext.Decoder) error {
	return json.UnmarshalDecode(in, (*jsontext.Value)(j))
}

// LocalDate and OffsetDateTime are for SchemaOf: texts with a day, and with a time in a time zone.
type (
	LocalDate      string
	OffsetDateTime string
)

// AnyNumber is for SchemaOf: a number, whole or not.
type AnyNumber float64

// Upload is a file in a form, see Parameters.Form.
type Upload struct{}

// Endpoint is what the schema says about a route besides the texts, which are comments. Nothing reads it while the server runs.
type Endpoint struct {
	Route       string // with the full path
	Pattern     string // that the router knows, if it is another one, see On
	ID          string // part of addresses in the documentation, so it never changes
	Tag         string
	Access      Access
	Scopes      []string // of an API token, one is enough
	Credentials []string // other than those of a user, see Accepts
	Internal    bool
	Slow        bool

	on, part, value string    // see On
	Status          int       // of an answer that is no error
	Also            []Failure // other answers that are no errors
	Media           []Media
	Failures        []Failure
	Handler         any
	In, Out         reflect.Type
}

type Access int

const (
	ForEverybody Access = iota
	ForUsers
	ForAdmins
	ForAdminsAndDemo // users of a demo may see it, too
)

// Media is the content type of a Raw answer.
type Media struct {
	Type   string
	Binary bool
}

// Failure is an error that clients of an endpoint should know, or another status with its meaning.
type Failure struct {
	Status int
	When   string
}

// Detail says more about an endpoint than its types.
type Detail func(*Endpoint)

// Status is for endpoints that answer with another status than 200, or 204 for None.
func Status(status int) Detail { return func(e *Endpoint) { e.Status = status } }

// Created is for endpoints that answer with status 201.
func Created(e *Endpoint) { e.Status = http.StatusCreated }

// Accepted is for endpoints that answer with status 202: the work goes on in the background.
func Accepted(e *Endpoint) { e.Status = http.StatusAccepted }

// Also names another status of With that is no error.
func Also(status int, when string) Detail {
	return func(e *Endpoint) { e.Also = append(e.Also, Failure{status, when}) }
}

// Sends names the content types of a Raw answer.
func Sends(types ...string) Detail {
	return func(e *Endpoint) {
		for _, t := range types {
			e.Media = append(e.Media, Media{Type: t, Binary: true})
		}
	}
}

// SendsText is like Sends for a text.
func SendsText(contentType string) Detail {
	return func(e *Endpoint) { e.Media = append(e.Media, Media{Type: contentType}) }
}

// Internal is for endpoints that only the web app uses. The documentation leaves them out.
func Internal(e *Endpoint) { e.Internal = true }

// On registers an endpoint at a wider route, if the router does not accept its own beside another one, because an address could be meant for either. The named
// part of the address must have this value.
func On(route, part, value string) Detail {
	return func(e *Endpoint) { e.on, e.part, e.value, e.Pattern = route, part, value, fullRoute(route) }
}

// Slow is for endpoints that may take longer than the server allows usually. Their work has to use WithoutTimeout as well.
func Slow(e *Endpoint) { e.Slow = true }

// Scopes names what an API token must be allowed to do, instead of read for GET and write for the rest.
func Scopes(scopes ...string) Detail { return func(e *Endpoint) { e.Scopes = scopes } }

// The credentials of endpoints that are registered as public, because they check them on their own.
const (
	GPSSourceBasic    = "gpsSourceBasic"
	GPSSourceToken    = "gpsSourceToken"
	GPSSourceQueryKey = "gpsSourceQueryKey"
	APIToken          = "apiToken" // also a session
	ShareLinkToken    = "shareLinkToken"
)

// Accepts names the credentials of a public endpoint; one is enough.
func Accepts(credentials ...string) Detail {
	return func(e *Endpoint) { e.Credentials = credentials }
}

// Fails names an error that clients should know. Those that follow from the access and the body are added by package openapi.
func Fails(status int, when string) Detail {
	return func(e *Endpoint) { e.Failures = append(e.Failures, Failure{status, when}) }
}

// User registers an endpoint for signed-in users.
func (a API) User[In, Out any](route, id string, h func(*http.Request, uuid.UUID, In) (Out, error), details ...Detail) {
	e := a.endpoint(ForUsers, route, id, h, reflect.TypeFor[In](), reflect.TypeFor[Out](), details)
	a.router.User(cmp.Or(e.on, route), forUser(e, h), e.Scopes...)
}

// Admin registers an endpoint for administrators.
func (a API) Admin[In, Out any](route, id string, h func(*http.Request, uuid.UUID, In) (Out, error), details ...Detail) {
	e := a.endpoint(ForAdmins, route, id, h, reflect.TypeFor[In](), reflect.TypeFor[Out](), details)
	a.router.Admin(route, forUser(e, h))
}

// AdminView is like Admin for an endpoint without secrets, which the users of a demo may see as well.
func (a API) AdminView[In, Out any](route, id string, h func(*http.Request, uuid.UUID, In) (Out, error), details ...Detail) {
	e := a.endpoint(ForAdminsAndDemo, route, id, h, reflect.TypeFor[In](), reflect.TypeFor[Out](), details)
	a.router.AdminView(route, forUser(e, h))
}

// Public registers an endpoint anyone can call. It returns what it registers, for Alias and Legacy.
func (a API) Public[In, Out any](route, id string, h func(*http.Request, In) (Out, error), details ...Detail) Handler {
	e := a.endpoint(ForEverybody, route, id, h, reflect.TypeFor[In](), reflect.TypeFor[Out](), details)
	status, slow := e.Status, e.Slow
	handler := func(w http.ResponseWriter, r *http.Request) error {
		if slow {
			WithoutDeadlines(w)
		}
		var in In
		if err := read(w, r, &in); err != nil {
			return err
		}
		out, err := h(r, in)
		if err != nil {
			return err
		}
		return answer(w, status, out)
	}
	a.router.Public(route, handler)
	return handler
}

func forUser[In, Out any](e *Endpoint, h func(*http.Request, uuid.UUID, In) (Out, error)) UserHandler {
	status, slow, part, value := e.Status, e.Slow, e.part, e.value // not e, which would stay in memory
	return func(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
		if part != "" && r.PathValue(part) != value {
			return problem.NotFound("NOT_FOUND", "Resource not found")
		}
		if slow {
			WithoutDeadlines(w)
		}
		var in In
		if err := read(w, r, &in); err != nil {
			return err
		}
		out, err := h(r, userID, in)
		if err != nil {
			return err
		}
		return answer(w, status, out)
	}
}

// endpoint is apart from the generic methods, which the compiler repeats for each pair of types.
func (a API) endpoint(access Access, route, id string, h any, in, out reflect.Type, details []Detail) *Endpoint {
	e := Endpoint{Route: fullRoute(route), ID: id, Tag: a.tag, Access: access, Status: http.StatusOK, Handler: h, In: in, Out: out}
	if out == reflect.TypeFor[None]() {
		e.Status = http.StatusNoContent
	}
	for _, detail := range details {
		detail(&e)
	}
	a.router.endpoints = append(a.router.endpoints, e)
	return &e
}

func read(w http.ResponseWriter, r *http.Request, in any) error {
	switch in := in.(type) {
	case *None:
		return nil
	case Input:
		p := Parameters{w: w, r: r}
		in.Read(&p)
		if p.err != nil {
			return p.err
		}
		if checked, ok := in.(interface{ Validate(*problem.Check) }); ok {
			check := problem.Check{Query: true}
			checked.Validate(&check)
			return check.Err()
		}
		return nil
	default:
		return ReadJSON(w, r, in)
	}
}

func answer(w http.ResponseWriter, status int, v any) error {
	switch v := v.(type) {
	case None:
		w.WriteHeader(status)
		return nil
	case Raw:
		return v(w)
	case sender:
		return v.send(w, status)
	}
	writeJSON(w, status, "application/json;charset=UTF-8", v)
	return nil
}

// TakeEndpoints returns what is known about the endpoints for the schema, and forgets it: the server does not need it.
func (router *Router) TakeEndpoints() []Endpoint {
	all := router.endpoints
	router.endpoints = nil
	return all
}
