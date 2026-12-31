package problem

import "testing"

func TestKeysOfMessages(t *testing.T) {
	for code, want := range map[string]string{"NOT_BLANK": "notBlank", "SIZE": "size", "DECIMAL_MAX": "decimalMax", "POSITIVE_OR_ZERO": "positiveOrZero", "VALID_AREA_BOUNDS": "validAreaBounds", "INVALID_VALUE": "invalidValue"} {
		if got := messageKey(code); got != "validation."+want {
			t.Errorf("%s: got %s", code, got)
		}
	}
}
