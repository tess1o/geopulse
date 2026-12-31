package timelineconfig

import (
	"encoding/json/jsontext"

	"github.com/tess1o/geopulse/backend-go/internal/lenient"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// changesRequest has the options to be changed. Null and names that do not exist are ignored.
type changesRequest map[string]jsontext.Value

// changes checks all values and returns them by name.
func (q changesRequest) changes() (map[string]any, error) {
	var check problem.Check
	changes := map[string]any{}
	for _, o := range options {
		sent, ok := q[o.name]
		if !ok || sent.Kind() == 'n' {
			continue
		}
		value, err := o.read(sent, &check)
		if err != nil {
			p := problem.BadRequest("BAD_REQUEST", "Malformed request body")
			p.Field = o.name
			return nil, p
		}
		if value != nil {
			changes[o.name] = value
		}
	}
	return changes, check.Err()
}

// read returns nil when there is no value.
func (o *option) read(sent jsontext.Value, check *problem.Check) (any, error) {
	switch o.kind {
	case boolean:
		return read[bool](sent, func(*bool) {})
	case text:
		return read(sent, func(v *string) { check.Pattern(o.name, v, o.pattern, o.low) })
	case whole:
		return read(sent, func(v *int) { check.Range(o.name, v, int(o.least), int(o.most), o.low, o.high) })
	default:
		return read(sent, func(v *float64) { check.BetweenWith(o.name, v, o.least, o.most, o.low, o.high) })
	}
}

func read[T any](sent jsontext.Value, check func(*T)) (any, error) {
	var v *T
	if err := lenient.Unmarshal(sent, &v); err != nil || v == nil {
		return nil, err
	}
	check(v)
	return *v, nil
}
