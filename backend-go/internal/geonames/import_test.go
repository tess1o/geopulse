package geonames_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/geonames"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func TestImporterKeepsCitiesWhenRefreshIsIncomplete(t *testing.T) {
	t.Parallel()
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	entry, err := z.Create("cities.txt")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(entry, "broken\n1\tKyiv\tKyiv\tKiev\t50.45\t30.52\tP\tPPLC\tUA\t\t12\t\t\t\t2967000\t\t187\tEurope/Kyiv\t2025-12-04\n")
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cities.zip" {
			w.Write(archive.Bytes())
			return
		}
		fmt.Fprint(w, "# comment\nus\tusa\t840\tUS\tUnited States\tWashington\t1\t1\tNA\t.us\tUSD\tDollar\t1\t#####\t^\\d{5}$\ten-US\t1\tCA,MX\t\nUS\tUSA\t840\tUS\tUnited States\tWashington\t9629091\t327167434\tNA\t.us\tUSD\tDollar\t1\t#####\t^\\d{5}$\ten-US\t6252001\tCA,MX\t\n"+
			"BE\tBEL\t056\tBE\tBelgium\tBrussels\t30510\t11422068\tEU\t.be\tEUR\tEuro\t32\t####\t^(\\d{4})$\tnl-BE\t2802361\tDE,NL\t\n")
	}))
	defer provider.Close()
	b := testkit.Start(t, testkit.Env{
		"GEOPULSE_GEONAMES_IMPORT_URL":                       provider.URL + "/cities.zip",
		"GEOPULSE_GEONAMES_COUNTRY_IMPORT_URL":               provider.URL + "/countries.txt",
		"GEOPULSE_GEONAMES_IMPORT_MIN_ROW_THRESHOLD":         "1",
		"GEOPULSE_GEONAMES_COUNTRY_IMPORT_MIN_ROW_THRESHOLD": "1",
	})
	importer := geonames.NewImporter(b.DB, b.Settings)
	importer.Run(t.Context())
	if got := testkit.Value[string](b, `SELECT timezone FROM geonames_city WHERE geonameid = 1`); got != "Europe/Kyiv" {
		t.Fatalf("city import: %q", got)
	}
	for _, code := range []string{"US", "us"} {
		if got := testkit.Value[string](b, `SELECT country_name FROM geonames_country WHERE iso_alpha2 = $1`, code); got != "United States of America" {
			t.Fatalf("country import of %s: %q", code, got)
		}
	}
	if got := testkit.Value[string](b, `SELECT country_name FROM geonames_country WHERE iso_alpha2 = 'BE'`); got != "Belgium" {
		t.Fatalf("other names stay as they are: %q", got)
	}
	b.Set("import.geonames.cities.force-refresh", "true")
	b.Set("import.geonames.cities.min-row-threshold", "2")
	b.Exec(`UPDATE geonames_city SET name = 'Previous Kyiv' WHERE geonameid = 1`)
	importer.Run(t.Context())
	if got := testkit.Value[string](b, `SELECT name FROM geonames_city WHERE geonameid = 1`); got != "Previous Kyiv" {
		t.Fatalf("incomplete refresh replaced previous import: %q", got)
	}
}
