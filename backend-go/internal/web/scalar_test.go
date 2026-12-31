package web

import (
	"encoding/json/v2"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValuesOfAnotherType(t *testing.T) {
	type request struct {
		Int    int      `json:"int,omitzero"`
		Long   *int64   `json:"long,omitzero"`
		Double *float64 `json:"double,omitzero"`
		Bool   *bool    `json:"bool,omitzero"`
		Text   string   `json:"text,omitzero"`
	}
	for body, want := range map[string]string{ // want is empty when the request is refused
		`{"int": "5", "long": " 9007199254740993 ", "double": "1e1", "bool": "True", "text": 5}`: `{"int":5,"long":9007199254740993,"double":10,"bool":true,"text":"5"}`,
		`{"int": 5.9, "long": 5.0, "bool": 0, "text": true}`:                                     `{"int":5,"long":5,"bool":false,"text":"true"}`,
		`{"int": "", "long": "", "double": " ", "bool": "null"}`:                                 `{}`,
		`{"int": null, "long": null, "double": null, "bool": null, "text": null}`:                `{}`,
		`{"long": "5.0"}`: "", `{"int": 2147483648}`: "", `{"long": 1e19}`: "", `{"long": true}`: "", `{"double": "NaN"}`: "", `{"double": "0x1"}`: "",
		`{"bool": "1"}`: "", `{"bool": "yes"}`: "", `{"text": {}}`: "", `{"int": [1]}`: "", `{"long": {}}`: "",
	} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		var q request
		err := ReadJSON(httptest.NewRecorder(), r, &q)
		got, _ := json.Marshal(q)
		if err != nil {
			got = nil
		}
		if string(got) != want {
			t.Errorf("%s: got %s %v, want %s", body, got, err, want)
		}
	}
}
