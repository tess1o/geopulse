package web

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/lenient"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

const maxBody = 1 << 20

// ReadJSON decodes the request body into v. The body must be declared as JSON: other sites can send forms and plain
// text without the browser asking first, but not JSON. If v has a method Validate, it is checked as well.
func ReadJSON(w http.ResponseWriter, r *http.Request, v any) error {
	given, err := ReadOptionalJSON(w, r, v, maxBody)
	if err != nil {
		return err
	}
	var check problem.Check
	if !given {
		check.Given("", false, "must not be null")
	} else if v, ok := v.(interface{ Validate(*problem.Check) }); ok {
		v.Validate(&check)
	}
	return check.Err()
}

// ReadOptionalJSON is like ReadJSON, for a body of up to most bytes. It returns false when there is none, or null.
func ReadOptionalJSON(w http.ResponseWriter, r *http.Request, v any, most int64) (given bool, err error) {
	given, err = readBody(w, r, v, most, lenient.Values)
	if _, ok := err.(*problem.Error); ok { // not one of a decoder, which has the field with it
		return given, err
	}
	return given, malformed(err)
}

// ReadStrictJSON takes no value of another type and no unknown field. Errors come as the decoder reports them.
func ReadStrictJSON(w http.ResponseWriter, r *http.Request, v any) (given bool, err error) {
	return readBody(w, r, v, maxBody, json.RejectUnknownMembers(true))
}

func readBody(w http.ResponseWriter, r *http.Request, v any, most int64, options json.Options) (given bool, err error) {
	body := jsontext.NewDecoder(http.MaxBytesReader(w, r.Body, most))
	kind := body.PeekKind()
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	empty := kind == 0 && errors.Is(readEnd(body), io.EOF)
	switch {
	case empty && mediaType == "", kind == 'n' && mediaType == "application/json":
		return false, nil
	case mediaType != "application/json":
		return false, &problem.Error{Status: http.StatusUnsupportedMediaType, Code: "UNSUPPORTED_MEDIA_TYPE", Detail: "The content-type header value must be application/json"}
	case empty:
		return false, nil
	}
	err = json.UnmarshalDecode(body, v, options)
	if err == nil && !errors.Is(readEnd(body), io.EOF) {
		err = errors.New("there is more than one value")
	}
	return true, err
}

// malformed tells the client which field could not be read.
func malformed(err error) error {
	if err == nil {
		return nil
	}
	p := problem.BadRequest("BAD_REQUEST", "Malformed request body")
	if e, ok := errors.AsType[*json.SemanticError](err); ok {
		p.Field = fieldName(e.JSONPointer)
	}
	return p
}

func readEnd(d *jsontext.Decoder) error {
	_, err := d.ReadToken()
	return err
}

// fieldName turns /points/0/lat into points[0].lat.
func fieldName(pointer jsontext.Pointer) string {
	var name string
	for token := range pointer.Tokens() {
		if _, err := strconv.Atoi(token); err == nil {
			name += "[" + token + "]"
		} else if name == "" {
			name = token
		} else {
			name += "." + token
		}
	}
	return name
}

// Optional is a field of a request where null means something else than leaving it out.
type Optional[T any] struct {
	Given bool
	Value *T // nil for null
}

func (Optional[T]) SchemaOf() any { return *new(T) }

func (o *Optional[T]) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	o.Given = true
	return json.UnmarshalDecode(d, &o.Value)
}

func NoContent(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// WriteOptional sends v, or 204 No Content when it is nil.
func WriteOptional[T any](w http.ResponseWriter, v *T) error {
	if v == nil {
		return NoContent(w)
	}
	return WriteJSON(w, v)
}

// TimeRange reads the query parameters from and to. They default to all time until now. Errors have the given code.
func TimeRange(r *http.Request, code string) (from, to time.Time, err error) {
	from, to = time.Unix(0, 0).UTC(), time.Now().UTC()
	if err = Instant(r, "from", &from); err == nil {
		err = Instant(r, "to", &to)
	}
	if err != nil {
		return from, to, problem.BadRequest(code, "Invalid time format. Use ISO-8601 format")
	}
	if from.After(to) {
		return from, to, problem.BadRequest(code, "Start time must be before end time")
	}
	return from, to, nil
}

// Instant sets t from a query parameter. Without the parameter t stays as it is.
func Instant(r *http.Request, name string, t *time.Time) error {
	if !r.URL.Query().Has(name) {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, r.URL.Query().Get(name))
	if err != nil {
		return err
	}
	*t = parsed
	return nil
}

// Number reads an optional number from the query.
func Number(r *http.Request, name string) (*float64, error) {
	text := r.URL.Query().Get(name)
	if text == "" {
		return nil, nil
	}
	v, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil, problem.NotFound("NOT_FOUND", "Invalid value for "+name)
	}
	return &v, nil
}

// Integer reads an optional whole number from the query.
func Integer(r *http.Request, name string) (*int64, error) {
	text := r.URL.Query().Get(name)
	if text == "" {
		return nil, nil
	}
	v, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return nil, problem.NotFound("NOT_FOUND", "Invalid value for "+name)
	}
	return &v, nil
}

// Int sets n from a query parameter. Without the parameter n stays as it is. As in Java, it has 32 bits.
func Int(r *http.Request, name string, n *int) error {
	text := r.URL.Query().Get(name)
	if text == "" {
		return nil
	}
	v, err := strconv.ParseInt(text, 10, 32)
	if err != nil {
		return problem.NotFound("NOT_FOUND", "Invalid value for "+name)
	}
	*n = int(v)
	return nil
}

// PathID reads a numeric ID from the path.
func PathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		return 0, problem.NotFound("NOT_FOUND", "Resource not found")
	}
	return id, nil
}

// OneOf is for UnmarshalText of a type that has only a few values.
func OneOf[T ~string](value *T, text []byte, allowed ...T) error {
	*value = T(text)
	if !slices.Contains(allowed, *value) {
		return fmt.Errorf("%q is not one of %v", text, allowed)
	}
	return nil
}

// PathUUID reads an ID from the path.
func PathUUID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return id, problem.NotFound("NOT_FOUND", "Resource not found")
	}
	return id, nil
}

// UUID reads an optional ID from the query.
func UUID(r *http.Request, name string) (*uuid.UUID, error) {
	text := r.URL.Query().Get(name)
	if text == "" {
		return nil, nil
	}
	id, err := uuid.Parse(text)
	if err != nil {
		return nil, problem.NotFound("NOT_FOUND", "Invalid value for "+name)
	}
	return &id, nil
}

// Choice reads an optional query parameter that has only a few values. Without it, it returns "".
func Choice(r *http.Request, name string, allowed []string) (string, error) {
	text := r.URL.Query().Get(name)
	if text != "" && !slices.Contains(allowed, text) {
		return "", problem.NotFound("NOT_FOUND", "Invalid value for "+name)
	}
	return text, nil
}
