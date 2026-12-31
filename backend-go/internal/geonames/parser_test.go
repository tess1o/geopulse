package geonames

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestGeoNamesCityRows(t *testing.T) {
	cityLine := strings.Split("3039163\tSant Julià de Lòria\tSant Julia de Loria\tSan Julia,Sant Julia de Loria\t42.46372\t1.49129\tP\tPPLA\tAD\t\t06\t\t\t\t8022\t\t921\tEurope/Andorra\t2013-11-23", "\t")
	want := []any{new(int64(3039163)), "Sant Julià de Lòria", "Sant Julia de Loria", "San Julia,Sant Julia de Loria", new(42.46372), new(1.49129),
		"P", "PPLA", "AD", "", "06", "", "", "", new(int64(8022)), (*int32)(nil), new(int32(921)), "Europe/Andorra",
		new(time.Date(2013, 11, 23, 0, 0, 0, 0, time.UTC))}
	if got := city(cityLine); !reflect.DeepEqual(got, want) {
		t.Fatalf("city row: %+v", got)
	}
	for _, i := range []int{0, 1, 4, 5} {
		broken := append([]string(nil), cityLine...)
		broken[i] = ""
		if got := city(broken); got != nil {
			t.Errorf("accepted a city without column %d", i)
		}
	}
	cityLine[6], cityLine[8] = "PP", "be"
	if row := city(cityLine); row[6] != "PP" || row[8] != "be" {
		t.Fatalf("city parser changed raw values: %v", row)
	}
}

func TestGeoNamesCountryRows(t *testing.T) {
	line := "BE\tBEL\t056\tBE\tBelgium\tBrussels\t30510\t11555997\tEU\t.be\tEUR\tEuro\t32\t####\t^\\d{4}$\tnl-BE,fr-BE,de-BE\t2802361\tFR,DE,LU,NL\t"
	rows := newRows(&datasets[1], strings.NewReader("#ISO\ta comment\n   \n"+line))
	if !rows.Next() {
		t.Fatal("missing the country after a comment and a blank line")
	}
	want := []any{int64(3), "BE", "BEL", new(int32(56)), "BE", "Belgium", "Brussels", new(float64(30510)), new(int64(11555997)),
		"EU", ".be", "EUR", "Euro", "32", "####", "^\\d{4}$", "nl-BE,fr-BE,de-BE", new(int64(2802361)), "FR,DE,LU,NL", ""}
	if got, err := rows.Values(); err != nil || !reflect.DeepEqual(got, want) || rows.Next() {
		t.Fatalf("country row: %+v (%v)", got, err)
	}
	fields := strings.Split(line, "\t")
	for _, i := range []int{0, 4} {
		broken := append([]string(nil), fields...)
		broken[i] = ""
		if got := country(broken); got != nil {
			t.Errorf("accepted a country without column %d", i)
		}
	}
	fields[0], fields[1], fields[8], fields[10], fields[17] = "uaa", "ukr", "eu", "uah", "pl,sk,hu,ro,md,ru,by"
	values := country(fields)
	if values[0] != "uaa" || values[1] != "ukr" || values[8] != "eu" || values[10] != "uah" || values[17] != "pl,sk,hu,ro,md,ru,by" {
		t.Fatalf("country parser changed raw values: %v", values)
	}
}
