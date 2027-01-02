package openapi

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

const module = "github.com/tess1o/geopulse/backend-go/"

// source knows what only the text of the code says: comments, and which constants a type has.
type source struct {
	root     string
	packages map[string]*pkg
}

type pkg struct {
	types     map[string]*declaredType
	functions map[string]string   // comments by "receiver.name", or ".name"
	constants map[string][]string // values by type
}

type declaredType struct {
	schema string            // its name in the document, or "", or - for none
	about  string            // directive about: its description
	opaque string            // directive opaque: "object" or "map" when the document does not say what is in it
	same   string            // the type of this package it is made from
	fields map[string]string // comments
}

// newSource finds the module around the working directory, which is where go test and go run begin.
func newSource() (*source, error) {
	dir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	for ; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return &source{root: dir, packages: map[string]*pkg{}}, nil
		}
		if dir == filepath.Dir(dir) {
			return nil, fmt.Errorf("the source of %s is needed", module)
		}
	}
}

func (s *source) load(path string) (*pkg, error) {
	if p := s.packages[path]; p != nil {
		return p, nil
	}
	dir, ok := strings.CutPrefix(path, module)
	if !ok {
		return nil, fmt.Errorf("package %q is not ours", path)
	}
	p := &pkg{types: map[string]*declaredType{}, functions: map[string]string{}, constants: map[string][]string{}}
	files, err := filepath.Glob(filepath.Join(s.root, dir, "*.go"))
	if err != nil {
		return nil, err
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, d := range file.Decls {
			p.add(d)
		}
	}
	s.packages[path] = p
	return p, nil
}

func (p *pkg) add(d ast.Decl) {
	if f, ok := d.(*ast.FuncDecl); ok {
		receiver := ""
		if f.Recv != nil {
			receiver = typeName(f.Recv.List[0].Type)
		}
		p.functions[receiver+"."+f.Name.Name] = comment(f.Doc)
		return
	}
	for _, spec := range d.(*ast.GenDecl).Specs {
		switch spec := spec.(type) {
		case *ast.TypeSpec:
			doc := spec.Doc
			if doc == nil {
				doc = d.(*ast.GenDecl).Doc
			}
			t := &declaredType{schema: directive("schema", comment(doc)), about: directive("about", comment(doc)), opaque: directive("opaque", comment(doc)), fields: map[string]string{}}
			if of, ok := spec.Type.(*ast.Ident); ok {
				t.same = of.Name
			}
			p.types[spec.Name.Name] = t
			if s, ok := spec.Type.(*ast.StructType); ok {
				for _, field := range s.Fields.List {
					for _, name := range field.Names {
						t.fields[name.Name] = comment(field.Doc)
					}
				}
			}
		case *ast.ValueSpec:
			for i, value := range spec.Values {
				literal, ok := value.(*ast.BasicLit)
				if spec.Type == nil || !ok || literal.Kind != token.STRING || i >= len(spec.Names) {
					continue
				}
				if text, _ := strconv.Unquote(literal.Value); text != "" {
					p.constants[typeName(spec.Type)] = append(p.constants[typeName(spec.Type)], text)
				}
			}
		}
	}
}

func typeName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.StarExpr:
		return typeName(e.X)
	case *ast.IndexExpr:
		return typeName(e.X)
	}
	return ""
}

// comment is the text with the directives, which CommentGroup.Text leaves out.
func comment(group *ast.CommentGroup) string {
	if group == nil {
		return ""
	}
	var lines []string
	for _, c := range group.List {
		lines = append(lines, strings.TrimPrefix(strings.TrimPrefix(c.Text, "//"), " "))
	}
	return strings.Join(lines, "\n")
}

func directive(name, comment string) string {
	for line := range strings.Lines(comment) {
		if value, ok := strings.CutPrefix(line, "openapi:"+name+" "); ok {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// text joins the lines of each paragraph and leaves out directives.
func text(comment string) string {
	var paragraphs []string
	for part := range strings.SplitSeq(comment, "\n\n") {
		lines := slices.DeleteFunc(strings.Split(part, "\n"), func(line string) bool { return strings.HasPrefix(line, "openapi:") })
		if joined := strings.TrimSpace(strings.Join(lines, " ")); joined != "" {
			paragraphs = append(paragraphs, joined)
		}
	}
	return strings.Join(paragraphs, "\n\n")
}

// function returns the comment of a function or method, for example "geofence.handler.rules-fm".
func (s *source) function(f any) (name, comment string, err error) {
	name = strings.TrimSuffix(runtime.FuncForPC(reflect.ValueOf(f).Pointer()).Name(), "-fm")
	slash := strings.LastIndex(name, "/")
	dot := slash + 1 + strings.Index(name[slash+1:], ".")
	p, err := s.load(name[:dot])
	if err != nil {
		return name, "", err
	}
	key := strings.NewReplacer("(*", "", ")", "").Replace(name[dot+1:])
	if !strings.Contains(key, ".") {
		key = "." + key
	}
	return name, p.functions[key], nil
}

func (s *source) typeOf(t reflect.Type) (*declaredType, *pkg, error) {
	p, err := s.load(t.PkgPath())
	if err != nil {
		return nil, nil, err
	}
	name, _, _ := strings.Cut(t.Name(), "[")
	if d := p.types[name]; d != nil {
		if same := p.types[d.same]; same != nil { // "type A B" has the fields and constants of B
			d = &declaredType{schema: d.schema, about: d.about, opaque: d.opaque, fields: same.fields}
		}
		return d, p, nil
	}
	return nil, nil, fmt.Errorf("%s is not declared at the top of its package", t)
}

var argument = regexp.MustCompile(`([\w./-]+)\.(\w+)`)

// schemaName is what the type is called in the document: PageResponseGeofenceEventDto for PageOf[Event].
func (s *source) schemaName(t reflect.Type) (string, error) {
	d, _, err := s.typeOf(t)
	if err != nil {
		return "", err
	}
	if d.schema == "" {
		return "", fmt.Errorf("%s needs a comment //openapi:schema Name", t)
	}
	name := d.schema
	_, arguments, _ := strings.Cut(t.Name(), "[")
	for _, a := range argument.FindAllStringSubmatch(arguments, -1) {
		p, err := s.load(a[1])
		if err != nil {
			return "", err
		}
		if of := p.types[a[2]]; of == nil || of.schema == "" {
			return "", fmt.Errorf("%s.%s needs a comment //openapi:schema Name", a[1], a[2])
		} else {
			name += of.schema
		}
	}
	return name, nil
}
