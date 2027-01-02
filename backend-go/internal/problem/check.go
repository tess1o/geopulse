package problem

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Violation is a value in a request that is not allowed. The codes and parameters are those of the Java backend, because
// clients translate them.
//
//openapi:schema ApiViolation
type Violation struct {
	// Invalid request field
	Field string `json:"field,omitzero"` // empty when it is about the whole request
	// Request location containing the field
	In string `json:"in"`
	// Stable machine-readable validation code
	Code string `json:"code" openapi:"as=ApiViolationCode"`
	// Primitive values used to format the validation message
	Parameters map[string]any `json:"parameters,omitempty"`
	// Localizable validation message
	Detail Message `json:"detail"`
}

// Message is a text clients can translate.
//
//openapi:schema MessageDescriptor
type Message struct {
	// Stable frontend translation key
	Key string `json:"key"`
	// Primitive values used to format the message
	Parameters map[string]any `json:"parameters"`
	// English fallback text
	Fallback string `json:"fallback"`
}

// Check collects what is wrong with a request, so that clients learn everything at once.
type Check struct {
	Query bool // the values are from the address, not from the body

	violations []Violation
	prefix     string
	rules      *[]Rule // see Rules
}

// Rule is what a check wants of a field.
type Rule struct {
	Field       string
	Code        string // of the violation: NOT_NULL, NOT_BLANK, NOT_EMPTY, POSITIVE, SIZE, PATTERN, EMAIL, or RANGE
	Least, Most float64
	Pattern     string
}

// Rules returns what a check looks for, for the OpenAPI schema.
func Rules(check func(*Check)) (rules []Rule) {
	check(&Check{rules: &rules})
	return rules
}

func (c *Check) wants(r Rule) {
	if c.rules != nil {
		r.Field = strings.TrimSuffix(c.prefix+r.Field, ".")
		*c.rules = append(*c.rules, r)
	}
}

// Err is nil when nothing is wrong.
func (c *Check) Err() error {
	if len(c.violations) == 0 {
		return nil
	}
	e := BadRequest("VALIDATION_FAILED", "")
	e.Violations = c.violations
	return e
}

// In checks a part of the request, whose fields are reported as part.field.
func (c *Check) In(part string, check func(*Check)) {
	inner := Check{Query: c.Query, prefix: c.prefix + part + ".", rules: c.rules}
	check(&inner)
	c.violations = append(c.violations, inner.violations...)
}

// Each checks the items of a list, whose fields are reported as list[0].field.
func Each[T any](c *Check, list string, items []T, check func(*T, *Check)) {
	for i := range items {
		c.In(list+"["+strconv.Itoa(i)+"]", func(c *Check) { check(&items[i], c) })
	}
}

func (c *Check) add(field, code, message string, parameters map[string]any) {
	if parameters == nil {
		parameters = map[string]any{}
	}
	in := "body"
	if c.Query {
		in = "query"
	}
	c.violations = append(c.violations, Violation{strings.TrimSuffix(c.prefix+field, "."), in, code, parameters, Message{messageKey(code), parameters, message}})
}

// messageKey is validation.notBlank for NOT_BLANK.
func messageKey(code string) string {
	words := strings.Split(strings.ToLower(code), "_")
	for i, word := range words[1:] {
		words[i+1] = strings.ToUpper(word[:1]) + word[1:]
	}
	return "validation." + strings.Join(words, "")
}

// Given wants a value to be there.
func (c *Check) Given(field string, given bool, message string) {
	c.wants(Rule{Field: field, Code: "NOT_NULL"})
	if !given {
		c.add(field, "NOT_NULL", message, nil)
	}
}

// True wants a condition that concerns several fields.
func (c *Check) True(field string, ok bool, message string) {
	if !ok {
		c.add(field, "ASSERT_TRUE", message, nil)
	}
}

func (c *Check) NotBlank(field, value, message string) {
	c.wants(Rule{Field: field, Code: "NOT_BLANK"})
	if strings.TrimSpace(value) == "" {
		c.add(field, "NOT_BLANK", message, nil)
	}
}

func (c *Check) NotEmpty(field string, length int, message string) {
	c.wants(Rule{Field: field, Code: "NOT_EMPTY"})
	if length == 0 {
		c.add(field, "NOT_EMPTY", message, nil)
	}
}

// Invalid is for rules that have a code of their own.
func (c *Check) Invalid(field, code, message string) {
	c.add(field, code, message, nil)
}

func (c *Check) Positive(field string, value int64) {
	c.wants(Rule{Field: field, Code: "POSITIVE"})
	if value <= 0 {
		c.add(field, "POSITIVE", "must be greater than 0", nil)
	}
}

// NotNegative accepts a value that is missing.
func (c *Check) NotNegative(field string, value *float64, message string) {
	c.wants(Rule{Field: field, Code: "RANGE", Most: math.Inf(1)})
	if value != nil && !(*value >= 0) {
		c.add(field, "POSITIVE_OR_ZERO", message, nil)
	}
}

func (c *Check) MostItems(field string, length, most int, message string) {
	c.wants(Rule{Field: field, Code: "SIZE", Most: float64(most)})
	if length > most {
		c.add(field, "SIZE", message, map[string]any{"min": 0, "max": most})
	}
}

// MaxLength counts characters like Java and JavaScript do: an emoji is two.
func (c *Check) MaxLength(field, value string, most int, message string) {
	c.wants(Rule{Field: field, Code: "SIZE", Most: float64(most)})
	if len(value) > most && len(utf16.Encode([]rune(value))) > most {
		c.add(field, "SIZE", message, map[string]any{"min": 0, "max": most})
	}
}

// Length accepts a value that is missing.
func (c *Check) Length(field string, value *string, least, most int, message string) {
	c.wants(Rule{Field: field, Code: "SIZE", Least: float64(least), Most: float64(most)})
	if value == nil {
		return
	}
	if n := len(utf16.Encode([]rune(*value))); n < least || n > most {
		c.add(field, "SIZE", message, map[string]any{"min": least, "max": most})
	}
}

// Pattern wants the whole value to match. It accepts a value that is missing.
func (c *Check) Pattern(field string, value *string, pattern *regexp.Regexp, message string) {
	c.wants(Rule{Field: field, Code: "PATTERN", Pattern: pattern.String()})
	if value != nil && !pattern.MatchString(*value) {
		c.add(field, "PATTERN", message, map[string]any{"pattern": pattern.String()})
	}
}

// An address needs a local part and a domain, but no dot in the domain: users of a home server may have "me@home".
var email = regexp.MustCompile(`^[\p{L}\p{N}!#$%&'*+/=?^_{|}~\x60-]+(\.[\p{L}\p{N}!#$%&'*+/=?^_{|}~\x60-]+)*@[\p{L}\p{N}]([\p{L}\p{N}-]*[\p{L}\p{N}])?(\.[\p{L}\p{N}]([\p{L}\p{N}-]*[\p{L}\p{N}])?)*$`)

const maxLocalPart = 64

func (c *Check) Email(field, value, message string) {
	c.wants(Rule{Field: field, Code: "EMAIL"})
	if value != "" && (!email.MatchString(value) || strings.Index(value, "@") > maxLocalPart) {
		c.add(field, "EMAIL", message, nil)
	}
}

// Range accepts a value that is missing.
func (c *Check) Range(field string, value *int, least, most int, messageLeast, messageMost string) {
	c.wants(Rule{Field: field, Code: "RANGE", Least: float64(least), Most: float64(most)})
	switch {
	case value == nil:
	case *value < least:
		c.add(field, "MIN", messageLeast, map[string]any{"min": least})
	case *value > most:
		c.add(field, "MAX", messageMost, map[string]any{"max": most})
	}
}

// Between accepts a value that is missing.
func (c *Check) Between(field string, value *float64, least, most float64, message string) {
	c.BetweenWith(field, value, least, most, message, message)
}

// BetweenWith has a message for each limit.
func (c *Check) BetweenWith(field string, value *float64, least, most float64, messageLeast, messageMost string) {
	c.wants(Rule{Field: field, Code: "RANGE", Least: least, Most: most})
	switch {
	case value == nil:
	case !(*value >= least):
		c.add(field, "DECIMAL_MIN", messageLeast, map[string]any{"min": decimal(least), "inclusive": true})
	case !(*value <= most):
		c.add(field, "DECIMAL_MAX", messageMost, map[string]any{"max": decimal(most), "inclusive": true})
	}
}

func decimal(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }
