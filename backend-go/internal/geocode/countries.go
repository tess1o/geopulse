package geocode

import (
	"cmp"
	_ "embed"
	"encoding/json/v2"
	"strings"
	"sync"
)

//go:embed countries.json
var countriesFile []byte

var countries = sync.OnceValue(func() (names map[string]string) {
	if err := json.Unmarshal(countriesFile, &names); err != nil {
		panic(err) // the file is part of the program
	}
	return names
})

// countryName returns the English name of a country.
func countryName(name string) string {
	name = strings.TrimSpace(name)
	return cmp.Or(countries()[name], name)
}
