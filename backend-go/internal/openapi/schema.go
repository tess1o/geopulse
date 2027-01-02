package openapi

import (
	"cmp"
	"encoding"
	"encoding/json/jsontext"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

// schemas makes the schemas of types.
type schemas struct {
	source *source
	named  Map[*Schema]
	made   map[string]reflect.Type

	promised map[string]bool // schemas that fields refer to by their name
}

const reference = "#/components/schemas/"

// known are the schemas that no type of the backend has.
var known = map[string]*Schema{
	"Instant":          {Type: "string", Format: "date-time", Example: "2022-03-10T16:15:50Z"},
	"OffsetDateTime":   {Type: "string", Format: "date-time", Example: "2022-03-10T12:15:50-04:00"},
	"LocalDate":        {Type: "string", Format: "date", Example: "2022-03-10"},
	"UUID":             {Type: "string", Format: "uuid", Pattern: "[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}"},
	"ApiErrorCode":     {Type: "string", Enum: errorCodes},
	"ApiViolationCode": {Type: "string", Enum: violationCodes},
}

var knownTypes = map[reflect.Type]string{
	reflect.TypeFor[time.Time]():          "Instant",
	reflect.TypeFor[web.OffsetDateTime](): "OffsetDateTime",
	reflect.TypeFor[web.LocalDate]():      "LocalDate",
	reflect.TypeFor[uuid.UUID]():          "UUID",
}

// stands is for types that write or read their own JSON.
type stands interface{ SchemaOf() any }

func (s *schemas) of(t reflect.Type) (*Schema, error) {
	if name, ok := knownTypes[t]; ok {
		return s.known(name)
	}
	switch t {
	case reflect.TypeFor[jsontext.Value]():
		return &Schema{null: true}, nil
	case reflect.TypeFor[web.AnyNumber]():
		return &Schema{Type: "number"}, nil
	case reflect.TypeFor[web.Upload]():
		return &Schema{Type: "string", Format: "binary"}, nil
	}
	if t.Kind() != reflect.Pointer && t.PkgPath() != "" {
		if v, ok := reflect.New(t).Elem().Interface().(stands); ok {
			looks := reflect.TypeOf(v.SchemaOf())
			if looks == nil { // any
				return &Schema{null: true}, nil
			}
			if looks != t { // else t embeds the type that says it looks like t, to add what is sent but not used
				return s.of(looks)
			}
		}
		_, stands := reflect.New(t).Elem().Interface().(stands)
		for _, m := range []string{"MarshalJSON", "MarshalJSONTo", "MarshalText"} {
			if _, ok := reflect.PointerTo(t).MethodByName(m); ok && !stands {
				return nil, fmt.Errorf("%s writes its own JSON; it needs a method SchemaOf, see web.With", t)
			}
		}
	}
	switch t.Kind() {
	case reflect.Pointer:
		of, err := s.of(t.Elem())
		if err != nil {
			return nil, err
		}
		of = new(*of)
		of.null = true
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
		return &Schema{null: true}, nil
	case reflect.String:
		return s.text(t)
	case reflect.Slice, reflect.Array:
		items, err := s.of(t.Elem())
		return &Schema{Type: "array", Items: items}, err
	case reflect.Map:
		values, err := s.of(t.Elem())
		return &Schema{Type: "object", Additional: values}, err
	case reflect.Struct:
		if t.Name() == "" {
			return s.object(t)
		}
		name, err := s.source.schemaName(t)
		if err != nil {
			return nil, err
		}
		if name == "-" {
			return s.object(t)
		}
		return s.name(name, t, func() (*Schema, error) { return s.object(t) })
	}
	return nil, fmt.Errorf("%s cannot be in the schema", t)
}

// text is a string, or one of the constants of its type.
func (s *schemas) text(t reflect.Type) (*Schema, error) {
	if t.PkgPath() == "" {
		return &Schema{Type: "string"}, nil
	}
	d, p, err := s.source.typeOf(t)
	if err != nil {
		return nil, err
	}
	values := p.constants[t.Name()]
	if same := p.types[t.Name()].same; len(values) == 0 && same != "" {
		values = p.constants[same]
	}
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
	if d.schema == "-" {
		return &Schema{Type: "string", Enum: values}, nil
	}
	return s.name(d.schema, t, func() (*Schema, error) { return &Schema{Type: "string", Enum: values}, nil })
}

// known refers to a schema that no type of the backend has.
func (s *schemas) known(name string) (*Schema, error) {
	if known[name] == nil { // that of a type in another package
		s.promised[name] = true
		return &Schema{Ref: reference + name}, nil
	}
	if _, ok := s.named.get(name); !ok {
		s.named = append(s.named, entry[*Schema]{name, known[name]})
	}
	return &Schema{Ref: reference + name}, nil
}

// name puts a schema into the components and returns the reference to it. Several types may have the same name if they look the same.
func (s *schemas) name(name string, t reflect.Type, build func() (*Schema, error)) (*Schema, error) {
	ref := &Schema{Ref: reference + name}
	before, known := s.made[name]
	if before == t {
		return ref, nil
	}
	if !known {
		s.made[name] = t // before it is built, because it may contain itself
	}
	built, err := build()
	if err != nil {
		return nil, err
	}
	if !known {
		s.named = append(s.named, entry[*Schema]{name, built})
		return ref, nil
	}
	first, _ := s.named.get(name)
	if a, b := published(first), published(built); first != nil && a != b {
		return nil, fmt.Errorf("%s and %s are both called %s, but differ:\n\t%s\n\t%s", before, t, name, a, b)
	}
	if first != nil { // what one of them may leave out or have as null is allowed
		first.always = slices.DeleteFunc(first.always, func(f string) bool { return !slices.Contains(built.always, f) })
		for _, p := range built.Properties {
			if same, _ := first.Properties.get(p.name); same != nil && p.value.null {
				same.null = true
			}
		}
		for _, h := range built.hidden {
			if first.hidden.index(h.name) < 0 {
				first.hidden = append(first.hidden, h)
			}
		}
	}
	return ref, nil
}

// published is a schema without what the checks of requests add later, which only one of two types may have.
func published(s *Schema) string {
	if s == nil {
		return ""
	}
	text := ""
	for _, p := range s.Properties {
		v := p.value
		if len(v.AllOf) > 0 {
			v = v.AllOf[0]
		}
		text += fmt.Sprint(p.name, ":", v.Ref, v.Type, v.Format, " ")
		if v.Items != nil {
			text += v.Items.Ref + v.Items.Type + " "
		}
	}
	return text + fmt.Sprint(s.Type, s.Enum)
}

// more returns a schema to which something can be added. That is not possible beside a reference.
func (s *schemas) more(of *Schema) *Schema {
	if of.Ref == "" {
		of = new(*of)
		return of
	}
	named := s.resolve(of)
	kind := "object"
	if named != nil { // else it is being built, so it is an object
		kind = named.Type
	}
	return &Schema{Type: kind, AllOf: []*Schema{{Ref: of.Ref}}, null: of.null}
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

func (s *schemas) object(t reflect.Type) (*Schema, error) {
	o, opaque := &Schema{Type: "object"}, ""
	if t.Name() != "" {
		d, _, err := s.source.typeOf(t)
		if err != nil {
			return nil, err
		}
		o.Description, opaque = d.about, d.opaque
	}
	if err := s.fields(o, t); err != nil {
		return nil, err
	}
	if opaque != "" {
		o.hidden, o.Properties = o.Properties, nil
		if opaque == "map" {
			o.Additional = &Schema{null: true}
		}
	}
	return o, nil
}

func (s *schemas) fields(o *Schema, t reflect.Type) error {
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
			if err := s.fields(o, embedded); err != nil {
				return err
			}
			continue
		}
		if name == "" {
			name = f.Name
		}
		extra, err := readTag(f.Tag.Get("openapi"))
		if err != nil {
			return fmt.Errorf("%s.%s: %w", t, f.Name, err)
		}
		var of *Schema
		switch as, items := extra["as"], extra["items"]; {
		case items != "":
			of = &Schema{Type: "array"}
			of.Items, err = s.known(items)
		case as == "":
			of, err = s.of(f.Type)
		case as == "string":
			of = &Schema{Type: "string", null: f.Type.Kind() == reflect.Pointer}
		default:
			if of, err = s.known(as); err == nil {
				of.null = f.Type.Kind() == reflect.Pointer
			}
		}
		if err != nil {
			return fmt.Errorf("%s.%s: %w", t, f.Name, err)
		}
		description, example := text(comments[f.Name]), f.Tag.Get("example")
		if description != "" || example != "" || s.hasMore(extra) {
			of = s.more(of)
			of.Description = description
			if example != "" {
				if of.Example, err = value(example, of.Type); err != nil {
					return fmt.Errorf("%s.%s: example: %w", t, f.Name, err)
				}
			}
			if err := of.add(extra); err != nil {
				return fmt.Errorf("%s.%s: %w", t, f.Name, err)
			}
		}
		if options == "" {
			o.always = append(o.always, name)
		}
		if _, ok := extra["required"]; ok {
			o.Required = append(o.Required, name)
		}
		if i := slices.IndexFunc(o.Properties, func(e entry[*Schema]) bool { return e.name == name }); i >= 0 {
			o.Properties[i].value = of // a field of the outer type hides one of an embedded type
		} else {
			o.Properties = append(o.Properties, entry[*Schema]{name, of})
		}
	}
	return nil
}

// readTag splits `openapi:"required,min=1"`. The tag is for what neither the type nor a check says:
// required, nullable, writeOnly, unique, as=NAME of another schema or as=string, items=NAME for those of a list, format=, min=, max=, minLength=, maxLength=, minItems=, maxItems=, default=.
func readTag(tag string) (map[string]string, error) {
	extra := map[string]string{}
	for part := range strings.SplitSeq(tag, ",") {
		if part == "" {
			continue
		}
		name, value, _ := strings.Cut(part, "=")
		if !slices.Contains([]string{"required", "nullable", "writeOnly", "unique", "as", "items", "format", "min", "max", "minLength", "maxLength", "minItems", "maxItems", "default"}, name) {
			return nil, fmt.Errorf("the tag openapi cannot have %q", name)
		}
		extra[name] = value
	}
	return extra, nil
}

func (s *schemas) hasMore(extra map[string]string) bool {
	for name := range extra {
		if name != "required" && name != "as" && name != "items" {
			return true
		}
	}
	return false
}

func (s *Schema) add(extra map[string]string) (err error) {
	for name, text := range extra {
		var n float64
		if strings.HasPrefix(name, "min") || strings.HasPrefix(name, "max") {
			if n, err = strconv.ParseFloat(text, 64); err != nil {
				return err
			}
		}
		switch name {
		case "nullable":
			s.Nullable = true
		case "writeOnly":
			s.WriteOnly = true
		case "unique":
			s.UniqueItems = true
		case "format":
			s.Format = text
		case "min":
			s.Minimum = &n
		case "max":
			s.Maximum = &n
		case "minLength":
			s.MinLength = new(int(n))
		case "maxLength":
			s.MaxLength = new(int(n))
		case "minItems":
			s.MinItems = new(int(n))
		case "maxItems":
			s.MaxItems = new(int(n))
		case "default":
			if s.Default, err = value(text, s.Type); err != nil {
				return err
			}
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
	s.apply(o, problem.Rules(empty.Interface().(checked).Validate), true)
	s.apply(o, problem.Rules(full.Interface().(checked).Validate), false) // some checks only look at what is there
}

// apply adds rules to the fields of an object. What is wanted of a value that is there does not say that it must be.
func (s *schemas) apply(o *Schema, rules []problem.Rule, must bool) {
	for _, r := range rules {
		parent, name, field := s.find(o, r.Field)
		if field == nil {
			continue
		}
		required := func() {
			if must && !slices.Contains(parent.Required, name) {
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

type checked interface{ Validate(*problem.Check) }

// find follows points[0].lat to the object with the field, and the field. It returns nil for what is no field, such as a rule about several.
func (s *schemas) find(o *Schema, path string) (parent *Schema, name string, field *Schema) {
	for part := range strings.SplitSeq(path, ".") {
		if field != nil {
			o = s.resolve(field)
		}
		if part == "<list element>" && field != nil { // as in Java, a list with checked elements says what they are instead of referring to it
			field = new(*s.resolve(field))
			parent.Properties[parent.Properties.index(name)].value.Items = field
			return &Schema{}, "", field
		}
		part, isItem := strings.CutSuffix(part, "[0]")
		parent, name = o, part
		if field, _ = o.Properties.get(part); field == nil {
			return nil, "", nil
		}
		if isItem {
			if field = s.resolve(field).Items; field == nil {
				return nil, "", nil
			}
		}
	}
	return parent, name, field
}

// fill gives pointers and lists something to point to.
func fill(v reflect.Value, depth int) {
	const deep = 6
	if depth > deep || v.Kind() != reflect.Struct && !v.CanSet() { // the fields of an embedded struct can be set even if its type is not exported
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
