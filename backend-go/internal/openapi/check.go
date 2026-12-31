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
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"
)

// everywhere are errors that every endpoint may answer with. They are not in the schema.
var everywhere = []int{http.StatusMethodNotAllowed, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusInternalServerError, http.StatusServiceUnavailable}

// Check compares a real answer with the schema. It returns nil for an endpoint that is not described.
func (d *Document) Check(method, address string, status int, contentType string, body []byte) error {
	address, _, _ = strings.Cut(address, "?")
	u, err := url.Parse("http://backend" + address)
	if err != nil {
		return nil
	}
	u.Path, u.RawPath = path.Clean(u.Path), ""
	_, route := d.mux.Handler(&http.Request{Method: method, URL: u, Host: u.Host})
	o := d.routes[route]
	if o == nil || slices.Contains(everywhere, status) {
		return nil
	}
	answer, ok := o.Responses.get(strconv.Itoa(status))
	if !ok {
		readsNumbers := slices.ContainsFunc(o.Parameters, func(p parameter) bool { return p.Schema.Type != "string" })
		if status == http.StatusNotFound && readsNumbers { // as in Java, a parameter that is no number makes the address wrong
			return nil
		}
		return fmt.Errorf("%s: status %d is not in the schema: %s", route, status, body)
	}
	if len(answer.Content) == 0 {
		if len(body) > 0 {
			return fmt.Errorf("%s: status %d has no content in the schema, but answers %s", route, status, body)
		}
		return nil
	}
	contentType, _, _ = strings.Cut(contentType, ";")
	content, ok := answer.Content.get(contentType)
	if !ok {
		return fmt.Errorf("%s: the schema has no %s for status %d", route, contentType, status)
	}
	if !strings.HasSuffix(contentType, "json") {
		return nil
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return fmt.Errorf("%s: %w", route, err)
	}
	if err := d.fits(content.Schema, v, ""); err != nil {
		return fmt.Errorf("%s: status %d: %w", route, status, err)
	}
	return nil
}

func (d *Document) fits(s *Schema, v any, at string) error {
	if v == nil && s.Nullable {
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
		for _, name := range s.Required {
			if _, ok := object[name]; !ok {
				return fmt.Errorf("%s.%s is missing", at, name)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(object)) {
			field, ok := s.Properties.get(name)
			if !ok {
				field = s.Additional
			}
			if field == nil {
				return fmt.Errorf("%s.%s is not in the schema", at, name)
			}
			if err := d.fits(field, object[name], at+"."+name); err != nil {
				return err
			}
		}
	}
	return nil
}
