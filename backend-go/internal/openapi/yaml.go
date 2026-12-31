package openapi

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"io"
	"regexp"
	"strings"
)

// YAML returns the document as a YAML file. Texts are quoted as in JSON, which YAML reads as well.
func (d *Document) YAML() ([]byte, error) {
	text, err := d.JSON()
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	in := jsontext.NewDecoder(bytes.NewReader(text))
	if err := yaml(&out, in, 0, false); err != nil {
		return nil, err
	}
	if _, err := in.ReadToken(); !errors.Is(err, io.EOF) {
		return nil, errors.New("there is more than one value")
	}
	return out.Bytes(), nil
}

var plain = regexp.MustCompile(`^[A-Za-z_$/][A-Za-z0-9_$/{}.-]*$`)

// yaml writes the next value. A value inside of an object or a list begins on a new line, unless it fits on one.
func yaml(out *bytes.Buffer, in *jsontext.Decoder, depth int, inList bool) error {
	kind := in.PeekKind()
	if kind != '{' && kind != '[' {
		v, err := in.ReadValue()
		out.Write(v)
		out.WriteByte('\n')
		return err
	}
	in.ReadToken()
	end := jsontext.Kind(kind + 2) // } or ]
	if in.PeekKind() == end {
		in.ReadToken()
		if depth > 0 && !inList {
			out.WriteByte(' ')
		}
		out.WriteString(map[jsontext.Kind]string{'{': "{}\n", '[': "[]\n"}[kind])
		return nil
	}
	if depth > 0 && !inList {
		out.WriteByte('\n')
	}
	for first := true; in.PeekKind() != end; first = false {
		if !first || !inList {
			out.WriteString(strings.Repeat("  ", depth))
		}
		if kind == '[' {
			out.WriteString("- ")
			if err := yaml(out, in, depth+1, true); err != nil {
				return err
			}
			continue
		}
		name, err := in.ReadValue()
		if err != nil {
			return err
		}
		if key := strings.Trim(string(name), `"`); plain.MatchString(key) && !isWord(key) {
			name = jsontext.Value(key)
		}
		out.Write(name)
		out.WriteByte(':')
		if next := in.PeekKind(); next != '{' && next != '[' {
			out.WriteByte(' ')
		}
		if err := yaml(out, in, depth+1, false); err != nil {
			return err
		}
	}
	_, err := in.ReadToken()
	return err
}

// isWord tells whether YAML would read a key as a boolean or nothing.
func isWord(key string) bool {
	switch strings.ToLower(key) {
	case "true", "false", "null", "yes", "no", "on", "off", "y", "n":
		return true
	}
	return false
}
