package openapi

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

// Check compares a real answer with what the code says about it, which is more than the document does: an answer has all its fields, except for those with
// omitzero or omitempty, and only pointers can be null. It returns nil for an endpoint that is not described.
func (d *Document) Check(method, address string, status int, contentType string, body []byte) error {
	address, _, _ = strings.Cut(address, "?")
	u, err := url.Parse("http://backend" + address)
	if err != nil {
		return nil
	}
	u.Path, u.RawPath = path.Clean(u.Path), ""
	_, route := d.mux.Handler(&http.Request{Method: method, URL: u, Host: u.Host})
	o := d.routes[route]
	if o == nil {
		return nil
	}
	contentType, _, _ = strings.Cut(contentType, ";")
	fits := func(s *Schema) error {
		var v any
		if err := json.Unmarshal(body, &v); err != nil {
			return fmt.Errorf("%s: %w", route, err)
		}
		if err := d.fits(s, v, ""); err != nil {
			return fmt.Errorf("%s: status %d: %w", route, status, err)
		}
		return nil
	}
	if status >= 300 { // the document names only some errors, but all look the same; trackers get what they expect
		if contentType == "application/problem+json" {
			return fits(d.problem)
		}
		return nil
	}
	_, mayBeNothing := reflect.New(o.Out).Elem().Interface().(interface{ MayBeNothing() })
	_, mayBeEmpty := reflect.New(o.Out).Elem().Interface().(interface{ MayBeEmpty() })
	isKnown := status == o.Status || slices.ContainsFunc(o.Also, func(f web.Failure) bool { return f.Status == status })
	switch {
	case status == http.StatusNoContent && (isKnown || mayBeNothing) || isKnown && o.Out == reflect.TypeFor[web.None]():
		if len(body) > 0 {
			return fmt.Errorf("%s: status %d has no content in the schema, but answers %s", route, status, body)
		}
		return nil
	case isKnown && len(body) == 0 && mayBeEmpty:
		return nil
	case !isKnown:
		return fmt.Errorf("%s: status %d is not in the schema: %s", route, status, body)
	case o.Out == reflect.TypeFor[web.Raw]():
		if !slices.ContainsFunc(o.Media, func(m web.Media) bool { return m.Type == contentType }) {
			return fmt.Errorf("%s: the schema has no %s", route, contentType)
		}
		return nil
	case contentType != "application/json":
		return fmt.Errorf("%s: the schema has no %s for status %d", route, contentType, status)
	}
	return fits(o.answer)
}

func (d *Document) fits(s *Schema, v any, at string) error {
	if v == nil && s.null {
		return nil
	}
	if len(s.AllOf) > 0 {
		s = s.AllOf[0]
	}
	if name, ok := strings.CutPrefix(s.Ref, reference); ok {
		if s, ok = d.Components.Schemas.get(name); !ok {
			return fmt.Errorf("%s: there is no schema %s", at, name)
		}
	}
	wrong := fmt.Errorf("%s is %v, not %s %s", at, v, s.Type, s.Format)
	switch s.Type {
	case "": // anything
	case "boolean":
		if _, ok := v.(bool); !ok {
			return wrong
		}
	case "number", "integer":
		n, ok := v.(float64)
		if !ok || s.Type == "integer" && n != math.Trunc(n) || s.Format == "int32" && math.Abs(n) > math.MaxInt32 {
			return wrong
		}
	case "string":
		text, ok := v.(string)
		if !ok {
			return wrong
		}
		var err error
		switch s.Format {
		case "date-time":
			_, err = time.Parse(time.RFC3339, text)
		case "date":
			_, err = time.Parse(time.DateOnly, text)
		case "uuid":
			_, err = uuid.Parse(text)
		}
		if err != nil || len(s.Enum) > 0 && !slices.Contains(s.Enum, text) {
			return errors.Join(wrong, err)
		}
	case "array":
		items, ok := v.([]any)
		if !ok {
			return wrong
		}
		for i, item := range items {
			if err := d.fits(s.Items, item, fmt.Sprintf("%s[%d]", at, i)); err != nil {
				return err
			}
		}
	case "object":
		object, ok := v.(map[string]any)
		if !ok {
			return wrong
		}
		for _, name := range s.always {
			if _, ok := object[name]; !ok {
				return fmt.Errorf("%s.%s is missing", at, name)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(object)) {
			field, ok := s.Properties.get(name)
			if !ok {
				field, ok = s.hidden.get(name)
			}
			if values, isMap := s.Additional.(*Schema); !ok && isMap {
				field, ok = values, true
			}
			if !ok {
				return fmt.Errorf("%s.%s is not in the schema", at, name)
			}
			if err := d.fits(field, object[name], at+"."+name); err != nil {
				return err
			}
		}
	}
	return nil
}
