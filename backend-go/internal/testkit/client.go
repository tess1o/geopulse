package testkit

import (
	"bytes"
	"encoding/json/v2"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strings"
	"sync"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/openapi"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

// client does not follow redirects: tests want to see them.
var client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// User is somebody who uses the API, signed in with a browser.
type User struct {
	ID    uuid.UUID
	Email string

	b       *Backend
	session string
	headers http.Header // instead of the session
}

// WithAPIToken returns the same user as a program that sends an API token with these scopes, separated by commas.
func (u *User) WithAPIToken(scopes string) *User {
	u.b.t.Helper()
	token := "gp_sa_" + uuid.New().String()
	u.b.Exec(`INSERT INTO user_api_tokens (id, user_id, name, token_hash, token_prefix, token_suffix, scopes)
		VALUES ($1, $2, 'test', encode(sha256($3::text::bytea), 'hex'), 'gp_sa_', right($3::text, 8), $4)`, uuid.New(), u.ID, token, scopes)
	return &User{ID: u.ID, Email: u.Email, b: u.b, headers: http.Header{"X-Api-Key": {token}}}
}

// Anonymous is somebody who is not signed in.
func (b *Backend) Anonymous() *User { return &User{b: b} }

// With returns the same user, who sends a header as well.
func (u *User) With(header, value string) *User {
	with := *u
	with.headers = u.headers.Clone()
	if with.headers == nil {
		with.headers = http.Header{}
	}
	with.headers.Add(header, value)
	return &with
}

// Bearer is somebody who sends this token.
func (b *Backend) Bearer(token string) *User {
	return b.Anonymous().With("Authorization", "Bearer "+token)
}

// Browser is somebody whose browser has this session cookie.
func (b *Backend) Browser(session string) *User {
	return b.Anonymous().With("Cookie", web.SessionCookie+"="+session)
}

// Cookie returns the value of a cookie that the response sets, or "".
func (r *Response) Cookie(name string) string {
	for _, c := range (&http.Response{Header: r.Header}).Cookies() {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

// Upload sends a file in a form.
func (u *User) Upload(method, path, field, contentType string, content []byte) *Response {
	u.b.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreatePart(textproto.MIMEHeader{"Content-Type": {contentType},
		"Content-Disposition": {`form-data; name="` + field + `"; filename="file"`}})
	if err != nil {
		u.b.t.Fatal(err)
	}
	part.Write(content)
	form.Close()
	return u.send(method, path, &body, form.FormDataContentType())
}

// PostForm sends a form without files.
func (u *User) PostForm(path string, form url.Values) *Response {
	u.b.t.Helper()
	return u.send(http.MethodPost, path, strings.NewReader(form.Encode()), "application/x-www-form-urlencoded")
}

func (u *User) Get(path string) *Response             { return u.Send(http.MethodGet, path, nil) }
func (u *User) Delete(path string) *Response          { return u.Send(http.MethodDelete, path, nil) }
func (u *User) Post(path string, body any) *Response  { return u.Send(http.MethodPost, path, body) }
func (u *User) Put(path string, body any) *Response   { return u.Send(http.MethodPut, path, body) }
func (u *User) Patch(path string, body any) *Response { return u.Send(http.MethodPatch, path, body) }

// Send calls the API; the path is without /api/v1, unless it begins with /api/ or is /mcp. A body is sent as JSON.
func (u *User) Send(method, path string, body any) *Response {
	u.b.t.Helper()
	if body == nil {
		return u.send(method, path, nil, "")
	}
	text, err := json.Marshal(body)
	if err != nil {
		u.b.t.Fatal(err)
	}
	return u.send(method, path, bytes.NewReader(text), "application/json")
}

func (u *User) send(method, path string, body io.Reader, contentType string) *Response {
	u.b.t.Helper()
	if !strings.HasPrefix(path, "/api/") && path != "/mcp" {
		path = "/api/v1" + path
	}
	r, err := http.NewRequestWithContext(u.b.t.Context(), method, u.b.url+path, body)
	if err != nil {
		u.b.t.Fatal(err)
	}
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	for name, values := range u.headers {
		r.Header[name] = slices.Clone(values)
	}
	if u.session != "" {
		r.AddCookie(&http.Cookie{Name: web.SessionCookie, Value: u.session})
	}
	response, err := client.Do(r)
	if err != nil {
		u.b.t.Fatal(err)
	}
	defer response.Body.Close()
	text, err := io.ReadAll(response.Body)
	if err != nil {
		u.b.t.Fatal(err)
	}
	if err := schema(u.b).Check(method, path, response.StatusCode, response.Header.Get("Content-Type"), text); err != nil {
		u.b.t.Errorf("the answer is not that of the OpenAPI schema: %v", err)
	}
	return &Response{Status: response.StatusCode, Header: response.Header, Body: text, b: u.b, call: method + " " + path}
}

var described struct {
	once     sync.Once
	document *openapi.Document
	err      error
}

// schema makes the OpenAPI schema once for all tests of a package. Every answer is compared with it.
func schema(b *Backend) *openapi.Document {
	described.once.Do(func() { described.document, described.err = openapi.New(b.Endpoints, "test") })
	if described.document == nil { // what is missing in it is reported by TestRoutesAreInTheSchema only
		b.t.Fatal(described.err)
	}
	return described.document
}

type Response struct {
	Status int
	Header http.Header
	Body   []byte

	b    *Backend
	call string
}

// Want ends the test unless the response has this status.
func (r *Response) Want(status int) *Response {
	r.b.t.Helper()
	if r.Status != status {
		r.b.t.Fatalf("%s: got status %d, want %d: %s", r.call, r.Status, status, r.Body)
	}
	return r
}

// WantProblem ends the test unless the response is this error. It returns its content.
func (r *Response) WantProblem(status int, code string) M {
	r.b.t.Helper()
	p := JSON[M](r.Want(status))
	if p["code"] != code || p["errorId"] == nil || r.Header.Get("Content-Type") != "application/problem+json" {
		r.b.t.Fatalf("%s: got %s, want error %s", r.call, r.Body, code)
	}
	return p
}

// JSON decodes the body. The fields of T need no tags.
func JSON[T any](r *Response) (v T) {
	r.b.t.Helper()
	if err := json.Unmarshal(r.Body, &v, json.MatchCaseInsensitiveNames(true)); err != nil {
		r.b.t.Fatalf("%s: %v in %s", r.call, err, r.Body)
	}
	return v
}

// PostBody sends any content.
func (u *User) PostBody(path, contentType string, body []byte) *Response {
	return u.SendBody(http.MethodPost, path, contentType, body)
}

// SendBody has the token that forms need.
func (u *User) SendBody(method, path, contentType string, body []byte) *Response {
	u.b.t.Helper()
	token := u.Get("/users/me").Cookie("csrf-token")
	return u.With("Cookie", "csrf-token="+token).With("X-CSRF-Token", token).send(method, path, bytes.NewReader(body), contentType)
}
