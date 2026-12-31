package web

import (
	"net/http"
	"reflect"
	"uuid"
)

// API registers the endpoints of one subject. The types of a handler say what it needs and what it answers, so the OpenAPI schema can be made from them
// (package openapi). What a handler needs is None, parameters (an Input), or else the JSON body of the request. It answers with JSON, or with None.
type API struct {
	router *Router
	tag    string
}

// API begins a group of endpoints, which have this tag in the schema.
func (router *Router) API(tag string) API { return API{router, tag} }

// None is for handlers that need nothing or answer nothing.
type None struct{}

// Endpoint is what the schema says about a route besides the texts, which are comments. Nothing reads it while the server runs.
type Endpoint struct {
	Route    string // with the full path
	ID       string // part of addresses in the documentation, so it never changes
	Tag      string
	Access   Access
	Scopes   []string // of an API token, one is enough
	Internal bool
	Status   int // of an answer that is no error
	Failures []Failure
	Handler  any
	In, Out  reflect.Type
}

type Access int

const (
	ForEverybody Access = iota
	ForUsers
	ForAdmins
	ForAdminsAndDemo // users of a demo may see it, too
)

// Failure is an error that clients of an endpoint should know.
type Failure struct {
	Status int
	When   string
}

// Detail says more about an endpoint than its types.
type Detail func(*Endpoint)

// Created is for endpoints that answer with status 201.
func Created(e *Endpoint) { e.Status = http.StatusCreated }

// Accepted is for endpoints that answer with status 202: the work goes on in the background.
func Accepted(e *Endpoint) { e.Status = http.StatusAccepted }

// Internal is for endpoints that only the web app uses. The documentation leaves them out.
func Internal(e *Endpoint) { e.Internal = true }

// Scopes names what an API token must be allowed to do, instead of read for GET and write for the rest.
func Scopes(scopes ...string) Detail { return func(e *Endpoint) { e.Scopes = scopes } }

// Fails names an error besides those that follow from the parameters, the body and the access.
func Fails(status int, when string) Detail {
	return func(e *Endpoint) { e.Failures = append(e.Failures, Failure{status, when}) }
}

// User registers an endpoint for signed-in users.
func (a API) User[In, Out any](route, id string, h func(*http.Request, uuid.UUID, In) (Out, error), details ...Detail) {
	e := a.endpoint(ForUsers, route, id, h, reflect.TypeFor[In](), reflect.TypeFor[Out](), details)
	a.router.User(route, forUser(e.Status, h), e.Scopes...)
}

// Admin registers an endpoint for administrators.
func (a API) Admin[In, Out any](route, id string, h func(*http.Request, uuid.UUID, In) (Out, error), details ...Detail) {
	e := a.endpoint(ForAdmins, route, id, h, reflect.TypeFor[In](), reflect.TypeFor[Out](), details)
	a.router.Admin(route, forUser(e.Status, h))
}

// AdminView is like Admin for an endpoint without secrets, which the users of a demo may see as well.
func (a API) AdminView[In, Out any](route, id string, h func(*http.Request, uuid.UUID, In) (Out, error), details ...Detail) {
	e := a.endpoint(ForAdminsAndDemo, route, id, h, reflect.TypeFor[In](), reflect.TypeFor[Out](), details)
	a.router.AdminView(route, forUser(e.Status, h))
}

// Public registers an endpoint anyone can call.
func (a API) Public[In, Out any](route, id string, h func(*http.Request, In) (Out, error), details ...Detail) {
	e := a.endpoint(ForEverybody, route, id, h, reflect.TypeFor[In](), reflect.TypeFor[Out](), details)
	status := e.Status
	a.router.Public(route, func(w http.ResponseWriter, r *http.Request) error {
		var in In
		if err := read(w, r, &in); err != nil {
			return err
		}
		out, err := h(r, in)
		if err != nil {
			return err
		}
		return answer(w, status, out)
	})
}

func forUser[In, Out any](status int, h func(*http.Request, uuid.UUID, In) (Out, error)) UserHandler {
	return func(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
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
		return p.err
	default:
		return ReadJSON(w, r, in)
	}
}

func answer(w http.ResponseWriter, status int, v any) error {
	if status == http.StatusNoContent {
		return NoContent(w)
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
