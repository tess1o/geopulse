package openapi

import (
	"cmp"
	"encoding"
	"encoding/json/jsontext"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// schemas makes the schemas of types. A request may leave out what no check wants, and null is the same as leaving out. An answer always has all its
// fields, except for those with omitzero or omitempty, and pointers may be null.
type schemas struct {
	source *source
	named  Map[*Schema]
	made   map[string]made
}

type made struct {
	of     reflect.Type
	answer bool
}

const reference = "#/components/schemas/"

var (
	timeType = reflect.TypeFor[time.Time]()
	uuidType = reflect.TypeFor[uuid.UUID]()
	rawType  = reflect.TypeFor[jsontext.Value]()
)

func (s *schemas) of(t reflect.Type, answer bool) (*Schema, error) {
	switch t {
	case timeType:
		return s.name("Instant", t, answer, func() (*Schema, error) {
			return &Schema{Type: "string", Format: "date-time", Example: "2022-03-10T16:15:50Z"}, nil
		})
	case uuidType:
		return s.name("UUID", t, answer, func() (*Schema, error) {
			return &Schema{Type: "string", Format: "uuid", Pattern: "[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}"}, nil
		})
	case rawType:
		return &Schema{}, nil
	}
	if t.Kind() != reflect.Pointer && t.PkgPath() != "" {
		for _, m := range []string{"MarshalJSON", "MarshalJSONTo", "MarshalText"} {
			if _, ok := reflect.PointerTo(t).MethodByName(m); ok {
				return nil, fmt.Errorf("%s writes its own JSON, which package openapi does not know", t)
			}
		}
	}
	switch t.Kind() {
	case reflect.Pointer:
		of, err := s.of(t.Elem(), answer)
		if err != nil || !answer {
			return of, err
		}
		of = s.more(of)
		of.Nullable = true
		return of, nil
	case reflect.Bool:
		return &Schema{Type: "boolean"}, nil
	case reflect.Int, reflect.Int32:
		return &Schema{Type: "integer", Format: "int32"}, nil
	case reflect.Int64:
		return &Schema{Type: "integer", Format: "int64"}, nil
	case reflect.Float64:
		return &Schema{Type: "number", Format: "double"}, nil
	case reflect.Interface:
		return &Schema{}, nil
	case reflect.String:
		return s.text(t, answer)
	case reflect.Slice, reflect.Array:
		items, err := s.of(t.Elem(), answer)
		return &Schema{Type: "array", Items: items}, err
	case reflect.Map:
		values, err := s.of(t.Elem(), answer)
		return &Schema{Type: "object", Additional: values}, err
	case reflect.Struct:
		if t.Name() == "" {
			return s.object(t, answer)
		}
		name, err := s.source.schemaName(t)
		if err != nil {
			return nil, err
		}
		return s.name(name, t, answer, func() (*Schema, error) { return s.object(t, answer) })
	}
	return nil, fmt.Errorf("%s cannot be in the schema", t)
}

// text is a string, or one of the constants of its type.
func (s *schemas) text(t reflect.Type, answer bool) (*Schema, error) {
	if t.PkgPath() == "" {
		return &Schema{Type: "string"}, nil
	}
	d, p, err := s.source.typeOf(t)
	if err != nil {
		return nil, err
	}
	values := p.constants[t.Name()]
	if reader, ok := reflect.New(t).Interface().(encoding.TextUnmarshaler); ok && len(values) > 0 {
		for _, v := range values {
			if err := reader.UnmarshalText([]byte(v)); err != nil {
				return nil, fmt.Errorf("%s does not accept its own constant: %w", t, err)
			}
		}
		if reader.UnmarshalText([]byte("?")) == nil {
			return nil, fmt.Errorf("%s accepts more than its constants", t)
		}
	}
	if len(values) == 0 {
		return &Schema{Type: "string"}, nil
	}
	if d.schema == "" {
		return nil, fmt.Errorf("%s needs a comment //openapi:schema Name", t)
	}
	return s.name(d.schema, t, answer, func() (*Schema, error) { return &Schema{Type: "string", Enum: values}, nil })
}

// name puts a schema into the components and returns the reference to it.
func (s *schemas) name(name string, t reflect.Type, answer bool, build func() (*Schema, error)) (*Schema, error) {
	ref := &Schema{Ref: reference + name}
	before, known := s.made[name]
	if known && before.of == t && before.answer == answer {
		return ref, nil
	}
	s.made[name] = made{t, answer} // before it is built, because it may contain itself
	built, err := build()
	if err != nil {
		return nil, err
	}
	if known {
		if first, _ := s.named.get(name); !reflect.DeepEqual(first, built) {
			return nil, fmt.Errorf("%s and %s are different, but both are called %s; or one type is in a request and in an answer", before.of, t, name)
		}
		return ref, nil
	}
	s.named = append(s.named, entry[*Schema]{name, built})
	return ref, nil
}

// more returns a schema to which something can be added. That is not possible beside a reference.
func (s *schemas) more(of *Schema) *Schema {
	if of.Ref == "" {
		return new(*of)
	}
	named := s.resolve(of)
	kind := "object"
	if named != nil { // else it is being built, so it is an object
		kind = named.Type
	}
	return &Schema{Type: kind, AllOf: []*Schema{of}}
}

func (s *schemas) resolve(of *Schema) *Schema {
	if len(of.AllOf) > 0 {
		of = of.AllOf[0]
	}
	if name, ok := strings.CutPrefix(of.Ref, reference); ok {
		of, _ = s.named.get(name)
	}
	return of
}

func (s *schemas) object(t reflect.Type, answer bool) (*Schema, error) {
	o := &Schema{Type: "object"}
	if err := s.fields(o, t, answer); err != nil {
		return nil, err
	}
	return o, nil
}

func (s *schemas) fields(o *Schema, t reflect.Type, answer bool) error {
	var comments map[string]string
	if t.Name() != "" {
		d, _, err := s.source.typeOf(t)
		if err != nil {
			return err
		}
		comments = d.fields
	}
	for f := range t.Fields() {
		tagged := f.Tag.Get("json")
		name, options, _ := strings.Cut(tagged, ",")
		if tagged == "-" || !f.IsExported() && !f.Anonymous {
			continue
		}
		if f.Anonymous && name == "" {
			embedded := f.Type
			if embedded.Kind() == reflect.Pointer {
				embedded = embedded.Elem()
			}
			if err := s.fields(o, embedded, answer); err != nil {
				return err
			}
			continue
		}
		of, err := s.of(f.Type, answer)
		if err != nil {
			return fmt.Errorf("%s.%s: %w", t, f.Name, err)
		}
		if name == "" {
			name = f.Name
		}
		description, example := text(comments[f.Name]), f.Tag.Get("example")
		if description != "" || example != "" {
			of = s.more(of)
			of.Description = description
			if example != "" {
				if of.Example, err = value(example, of.Type); err != nil {
					return fmt.Errorf("%s.%s: example: %w", t, f.Name, err)
				}
			}
		}
		if i := slices.IndexFunc(o.Properties, func(e entry[*Schema]) bool { return e.name == name }); i >= 0 {
			o.Properties[i].value = of // a field of the outer type hides one of an embedded type
		} else {
			o.Properties = append(o.Properties, entry[*Schema]{name, of})
		}
		if answer && options == "" {
			o.Required = append(o.Required, name)
		}
	}
	return nil
}

// value turns the text of an example into JSON.
func value(text, kind string) (any, error) {
	if kind == "string" {
		return text, nil
	}
	v := jsontext.Value(text)
	if !v.IsValid() {
		return nil, fmt.Errorf("%s is no JSON", text)
	}
	return v, nil
}

// limit adds what the checks of a request want.
func (s *schemas) limit(o *Schema, in reflect.Type) {
	if _, ok := reflect.New(in).Interface().(checked); !ok {
		return
	}
	empty, full := reflect.New(in), reflect.New(in)
	fill(full.Elem(), 0)
	for i, v := range []reflect.Value{empty, full} { // some checks only look at what is there
		for _, r := range problem.Rules(v.Interface().(checked).Validate) {
			parent, name, field := s.find(o, r.Field)
			if field == nil {
				continue
			}
			required := func() {
				if i == 0 && !slices.Contains(parent.Required, name) {
					parent.Required = append(parent.Required, name)
					slices.SortFunc(parent.Required, func(a, b string) int { return cmp.Compare(parent.Properties.index(a), parent.Properties.index(b)) })
				}
			}
			switch r.Code {
			case "NOT_NULL":
				required()
			case "NOT_BLANK":
				required()
				field.Pattern = `\S`
			case "NOT_EMPTY":
				required()
				if field.Type == "array" {
					field.MinItems = new(1)
				} else {
					field.MinLength = new(1)
				}
			case "POSITIVE":
				field.Minimum, field.ExclusiveMinimum = new(0.0), true
			case "SIZE":
				least, most := &field.MinLength, &field.MaxLength
				if field.Type == "array" {
					least, most = &field.MinItems, &field.MaxItems
				}
				if r.Least > 0 {
					*least = new(int(r.Least))
				}
				if r.Most < math.MaxInt32 {
					*most = new(int(r.Most))
				}
			case "RANGE":
				field.Minimum = new(r.Least)
				if r.Most < math.MaxInt32 {
					field.Maximum = new(r.Most)
				}
			case "PATTERN":
				field.Pattern = r.Pattern
			case "EMAIL":
				field.Format = "email"
			}
		}
	}
}

type checked interface{ Validate(*problem.Check) }

// find follows points[0].lat to the object with the field, and the field. It returns nil for what is no field, such as a rule about several.
func (s *schemas) find(o *Schema, path string) (parent *Schema, name string, field *Schema) {
	for part := range strings.SplitSeq(path, ".") {
		if field != nil {
			o = s.resolve(field)
		}
		part, isItem := strings.CutSuffix(part, "[0]")
		parent, name = o, part
		if field, _ = o.Properties.get(part); field == nil {
			return nil, "", nil
		}
		if isItem {
			field = s.resolve(field).Items
		}
	}
	return parent, name, field
}

// fill gives pointers and lists something to point to.
func fill(v reflect.Value, depth int) {
	const deep = 6
	if depth > deep || !v.CanSet() {
		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem(), depth+1)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(v.Index(0), depth+1)
	case reflect.Struct:
		for i := range v.NumField() {
			fill(v.Field(i), depth+1)
		}
	}
}
