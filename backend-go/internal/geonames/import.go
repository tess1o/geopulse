package geonames

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

// dataset is a file of geonames.org and the table for it.
type dataset struct {
	name    string // in the settings
	table   string
	columns []string // of the table, in the order of the file; the first is the key
	// parse returns the values of a line, or nil for a line without any.
	parse func(fields []string) []any
}

var datasets = []dataset{
	{"cities", "geonames_city", []string{"geonameid", "name", "asciiname", "alternatenames", "latitude", "longitude", "feature_class", "feature_code",
		"country_code", "cc2", "admin1_code", "admin2_code", "admin3_code", "admin4_code", "population", "elevation", "dem", "timezone", "modification_date"}, city},
	{"countries", "geonames_country", []string{"iso_alpha2", "iso_alpha3", "iso_numeric", "fips_code", "country_name", "capital", "area_sq_km", "population",
		"continent", "tld", "currency_code", "currency_name", "phone", "postal_code_format", "postal_code_regex", "languages", "geonameid", "neighbors",
		"equivalent_fips_code"}, country},
}

// Importer downloads the cities and countries when they are not there.
type Importer struct {
	db       *pg.Pool
	settings *settings.Store
}

func NewImporter(db *pg.Pool, settings *settings.Store) *Importer { return &Importer{db, settings} }

// Run is for the start of the server. Errors are logged, and the next start tries again.
func (i *Importer) Run(ctx context.Context) {
	for _, d := range datasets {
		if err := i.update(ctx, &d); err != nil && ctx.Err() == nil {
			slog.Error("GeoNames not imported", "data", d.name, "error", err)
		}
	}
}

func (i *Importer) update(ctx context.Context, d *dataset) error {
	v, err := i.settings.Get(ctx)
	if err != nil {
		return err
	}
	option := func(name string) string { return "import.geonames." + d.name + "." + name }
	if !v.Bool(option("enabled")) {
		return nil
	}
	least := max(1, v.Int(option("min-row-threshold")))
	existing, err := store{i.db}.count(ctx, d.table)
	if err != nil || existing >= least && !v.Bool(option("force-refresh")) {
		return err
	}
	seconds := func(name string) time.Duration { return time.Duration(max(1, v.Int(option(name)))) * time.Second }
	address := strings.TrimSpace(v.String(option("url")))
	slog.Info("importing GeoNames", "data", d.name, "from", address, "existing", existing)
	file, err := download(ctx, address, seconds("connect-timeout-seconds"), seconds("read-timeout-seconds"))
	if err != nil {
		return fmt.Errorf("download from %s: %w", address, err)
	}
	defer file.Close()
	count, err := i.load(ctx, d, file, least)
	if err == nil {
		slog.Info("GeoNames imported", "data", d.name, "rows", count)
	}
	return err
}

func (i *Importer) load(ctx context.Context, d *dataset, file io.Reader, least int) (count int, err error) {
	return count, pg.InTx(ctx, i.db, func(tx pg.DB) error {
		count, err = store{tx}.replace(ctx, d, newRows(d, file), least)
		return err
	})
}

func errTooFew(count, least int) error {
	return fmt.Errorf("there are only %d rows and not at least %d; the old ones are kept", count, least)
}

// rows gives the lines of a file to the database.
type rows struct {
	d      *dataset
	lines  *bufio.Scanner
	number int64
	values []any
}

func newRows(d *dataset, file io.Reader) *rows {
	lines := bufio.NewScanner(file)
	lines.Buffer(nil, 1<<20) // names in all languages make some lines long
	return &rows{d: d, lines: lines}
}

func (r *rows) Next() bool {
	for r.lines.Scan() {
		r.number++
		if fields := strings.Split(r.lines.Text(), "\t"); len(fields) >= len(r.d.columns) {
			if values := r.d.parse(fields); values != nil {
				r.values = append([]any{r.number}, values...)
				return true
			}
		}
	}
	return false
}

func (r *rows) Values() ([]any, error) { return r.values, nil }
func (r *rows) Err() error             { return r.lines.Err() }

func city(f []string) []any {
	id, lat, lon := whole[int64](f[0]), decimal(f[4]), decimal(f[5])
	if id == nil || f[1] == "" || lat == nil || lon == nil {
		return nil
	}
	return []any{id, f[1], f[2], f[3], lat, lon, f[6], f[7], f[8], f[9], f[10], f[11], f[12], f[13], whole[int64](f[14]), whole[int32](f[15]),
		whole[int32](f[16]), f[17], day(f[18])}
}

func country(f []string) []any {
	if strings.HasPrefix(strings.TrimSpace(f[0]), "#") || f[0] == "" || f[4] == "" {
		return nil
	}
	name := f[4]
	if strings.EqualFold(f[0], "US") {
		name = "United States of America" // as the geocoding providers write it
	}
	return []any{f[0], f[1], whole[int32](f[2]), f[3], name, f[5], decimal(f[6]), whole[int64](f[7]), f[8], f[9], f[10], f[11], f[12], f[13], f[14], f[15],
		whole[int64](f[16]), f[17], f[18]}
}

// whole returns nil when the text is not a number that fits.
func whole[T int32 | int64](text string) *T {
	n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil || int64(T(n)) != n {
		return nil
	}
	return new(T(n))
}

func decimal(text string) *float64 {
	n, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return nil
	}
	return &n
}

func day(text string) *time.Time {
	t, err := time.Parse(time.DateOnly, strings.TrimSpace(text))
	if err != nil {
		return nil
	}
	return &t
}
