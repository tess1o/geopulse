// Package lenient decodes JSON from other programs: numbers and booleans may be sent as text, and the other way round.
package lenient

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Values reads single values that are sent as another JSON type, like the Java backend: "5" and 5.0 as 5, "true" and 1 as
// true, 5 as "5", and an empty text as no value. Programs that send positions do that, and so do database drivers that
// return large numbers as text. As in Java, an int has 32 bits; numbers that may be larger are int64.
var Values = json.WithUnmarshalers(json.JoinUnmarshalers(
	scalar(func(kind jsontext.Kind, text string) (int, error) {
		n, err := whole(kind, text, 32)
		return int(n), err
	}),
	scalar(func(kind jsontext.Kind, text string) (int64, error) { return whole(kind, text, 64) }),
	scalar(func(kind jsontext.Kind, text string) (float64, error) {
		if kind == '"' && strings.Trim(text, "+-.0123456789eE") != "" { // such as NaN or 0x1
			return 0, errType
		}
		return number(kind, text)
	}),
	scalar(func(kind jsontext.Kind, text string) (bool, error) {
		switch {
		case kind == 't' || kind == '"' && (text == "true" || text == "True" || text == "TRUE"):
			return true, nil
		case kind == 'f' || kind == '"' && (text == "false" || text == "False" || text == "FALSE"):
			return false, nil
		}
		n, err := strconv.ParseInt(text, 10, 64)
		if kind == '"' {
			err = errType
		}
		return n != 0, err
	}),
	json.UnmarshalFromFunc(func(d *jsontext.Decoder, v *string) error {
		if kind := d.PeekKind(); kind != '0' && kind != 't' && kind != 'f' {
			return errors.ErrUnsupported // the usual way
		}
		text, err := d.ReadValue()
		*v = string(text)
		return err
	}),
))

var errType = errors.New("a value of another type is needed")

// scalar makes a reader for T and *T of a function that gets a number, a boolean, or a text that is not blank.
func scalar[T any](parse func(kind jsontext.Kind, text string) (T, error)) *json.Unmarshalers {
	read := func(d *jsontext.Decoder) (*T, error) {
		switch d.PeekKind() {
		case '"', '0', 't', 'f':
		default:
			return nil, errors.ErrUnsupported // the usual way: null is no value, and the rest an error
		}
		token, err := d.ReadToken()
		if err != nil {
			return nil, err
		}
		kind, text := token.Kind(), token.String()
		if kind == '"' {
			if text = strings.TrimSpace(text); text == "" || text == "null" {
				return nil, nil
			}
		}
		v, err := parse(kind, text)
		return &v, err
	}
	return json.JoinUnmarshalers(
		json.UnmarshalFromFunc(func(d *jsontext.Decoder, v **T) (err error) {
			read, err := read(d)
			if err == nil {
				*v = read
			}
			return err
		}),
		json.UnmarshalFromFunc(func(d *jsontext.Decoder, v *T) error {
			read, err := read(d)
			if err == nil && read != nil {
				*v = *read
			}
			return err
		}))
}

func number(kind jsontext.Kind, text string) (float64, error) {
	if kind != '0' && kind != '"' {
		return 0, errType
	}
	return strconv.ParseFloat(text, 64)
}

// whole leaves out the fraction of a number, but does not accept one in a text.
func whole(kind jsontext.Kind, text string, bits int) (int64, error) {
	n, err := strconv.ParseInt(text, 10, bits)
	if err == nil || kind == '"' {
		return n, err
	}
	f, err := number(kind, text)
	if limit := math.Ldexp(1, bits-1); err != nil || f <= -limit || f >= limit {
		return 0, fmt.Errorf("not a number of %d bits", bits)
	}
	return int64(f), nil
}

func Unmarshal(data []byte, v any) error { return json.Unmarshal(data, v, Values) }
