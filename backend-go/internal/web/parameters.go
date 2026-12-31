package web

import (
	"encoding"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// Input is what an endpoint needs from a request, if that is more than a JSON body.
type Input interface {
	// Read says which parameters there are and where they belong. It must not depend on their values, because the schema is made with it as well.
	Read(*Parameters)
}

// Parameters are the values in a request. After the first one that is wrong nothing more is read.
type Parameters struct {
	w     http.ResponseWriter
	r     *http.Request
	query url.Values
	err   error
	seen  func(Parameter) // instead of reading
}

// Parameter describes one of the values.
type Parameter struct {
	In                string // path or query, or body, which has no name and no text
	Name, Description string
	Example           any // or nil
	Value             any // points to where it belongs, with the value it has when the parameter is left out
}

// Describe tells what an input consists of, without a request.
func Describe(in Input, seen func(Parameter)) { in.Read(&Parameters{seen: seen}) }

// Path reads a part of the address.
func (p *Parameters) Path(name string, value any, description string, example ...any) {
	if p.describes("path", name, value, description, example) || p.err != nil {
		return
	}
	if set(value, p.r.PathValue(name)) != nil {
		p.err = problem.NotFound("NOT_FOUND", "Resource not found")
	}
}

// Query reads a parameter after the question mark. Without it, value stays as it is, which is the default.
func (p *Parameters) Query(name string, value any, description string, example ...any) {
	if p.describes("query", name, value, description, example) || p.err != nil {
		return
	}
	if p.query == nil {
		p.query = p.r.URL.Query()
	}
	if text := p.query.Get(name); text != "" && set(value, text) != nil {
		p.err = problem.NotFound("NOT_FOUND", "Invalid value for "+name)
	}
}

// Body reads the JSON of the request like ReadJSON.
func (p *Parameters) Body(value any) {
	if p.describes("body", "", value, "", nil) || p.err != nil {
		return
	}
	p.err = ReadJSON(p.w, p.r, value)
}

func (p *Parameters) describes(in, name string, value any, description string, example []any) bool {
	if p.seen == nil {
		return false
	}
	described := Parameter{In: in, Name: name, Description: description, Value: value}
	if len(example) > 0 {
		described.Example = slices.Clone(example)[0]
	}
	p.seen(described)
	return true
}

// set reads a value as the Java backend does: an int has 32 bits, and every text but "true" is false.
func set(value any, text string) (err error) {
	switch v := value.(type) {
	case *string:
		*v = text
	case *bool:
		*v = strings.EqualFold(text, "true")
	case *int:
		var n int64
		n, err = strconv.ParseInt(text, 10, 32)
		*v = int(n)
	case *int64:
		*v, err = strconv.ParseInt(text, 10, 64)
	case **int64:
		*v = new(int64)
		**v, err = strconv.ParseInt(text, 10, 64)
	case *uuid.UUID:
		*v, err = uuid.Parse(text)
	case encoding.TextUnmarshaler:
		err = v.UnmarshalText([]byte(text))
	default:
		panic(fmt.Sprintf("a parameter cannot be a %T", value))
	}
	return err
}
