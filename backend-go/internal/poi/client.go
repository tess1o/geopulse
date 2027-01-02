package poi

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const mostAnswer = 8 << 20

func (o options) send(ctx context.Context, method, address, contentType string, body io.Reader, timeout time.Duration, answer any) (status int, err error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return 0, err
	}
	r.Header.Set("User-Agent", o.userAgent())
	r.Header.Set("Accept", "application/json")
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
		r.Header.Set("Accept", "application/sparql-results+json")
	}
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		if e, ok := errors.AsType[*url.Error](err); ok {
			err = e.Err
		}
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode/100 != 2 {
		return response.StatusCode, fmt.Errorf("HTTP %d", response.StatusCode)
	}
	return response.StatusCode, json.UnmarshalRead(io.LimitReader(response.Body, mostAnswer), answer)
}

// ask sends a query in the language SPARQL to Wikidata.
func (o options) ask(ctx context.Context, query string, timeout time.Duration, answer any) (int, error) {
	form := url.Values{"query": {query}}.Encode()
	return o.send(ctx, http.MethodPost, strings.TrimRight(o.wikidata(), "/")+"/sparql", "application/x-www-form-urlencoded", strings.NewReader(form), timeout, answer)
}

// candidate is a sight Wikidata knows.
type candidate struct {
	id, name, description string
	lat, lon              float64
	imageFile             string // at Commons
}

// search returns what has a photo and a name.
func (o options) search(ctx context.Context, a area) ([]candidate, error) {
	number := func(v float64) string { return strconv.FormatFloat(v, 'f', 6, 64) }
	query := fmt.Sprintf(`SELECT ?item ?itemLabel ?coord ?image ?desc WHERE {
  SERVICE wikibase:box {
    ?item wdt:P625 ?coord .
    bd:serviceParam wikibase:cornerWest "Point(%s %s)"^^geo:wktLiteral .
    bd:serviceParam wikibase:cornerEast "Point(%s %s)"^^geo:wktLiteral .
  }
  ?item wdt:P18 ?image .
  OPTIONAL { ?item schema:description ?desc FILTER(lang(?desc) = "%[5]s") }
  SERVICE wikibase:label { bd:serviceParam wikibase:language "%[5]s". }
}
LIMIT %[6]d
`, number(a.west), number(a.south), number(a.east), number(a.north), o.language(), o.most())
	type value struct {
		Value string `json:"value"`
	}
	var answer struct {
		Results struct {
			Bindings []struct {
				Item  value `json:"item"`
				Label value `json:"itemLabel"`
				Coord value `json:"coord"`
				Image value `json:"image"`
				Desc  value `json:"desc"`
			} `json:"bindings"`
		} `json:"results"`
	}
	if _, err := o.ask(ctx, query, time.Minute, &answer); err != nil {
		return nil, err
	}
	var found []candidate
	for _, b := range answer.Results.Bindings {
		c := candidate{id: b.Item.Value[strings.LastIndex(b.Item.Value, "/")+1:], name: b.Label.Value, description: b.Desc.Value, imageFile: fileOf(b.Image.Value)}
		var ok bool
		if c.lat, c.lon, ok = pointOf(b.Coord.Value); ok && c.id != "" && strings.TrimSpace(c.name) != "" && c.name != c.id && c.imageFile != "" { // without a name Wikidata sends the ID
			found = append(found, c)
		}
	}
	return found, nil
}

var point = regexp.MustCompile(`\(\s*(\S+)\s+(\S+)\s*\)`)

func pointOf(text string) (lat, lon float64, ok bool) {
	m := point.FindStringSubmatch(text)
	if m == nil {
		return 0, 0, false
	}
	lon, e1 := strconv.ParseFloat(m[1], 64)
	lat, e2 := strconv.ParseFloat(m[2], 64)
	return lat, lon, e1 == nil && e2 == nil && lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
}

// fileOf returns the name of a file at Commons from its address.
func fileOf(address string) string {
	_, name, ok := strings.Cut(address, "Special:FilePath/")
	if !ok {
		return ""
	}
	name, _, _ = strings.Cut(name, "?")
	name, err := url.QueryUnescape(name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(name)
}

// photo is a file at Commons whose licence is known.
type photo struct{ url, page, author, license, licenseURL string }

// photos returns those that may be shown, by the name of the file.
func (o options) photos(ctx context.Context, files []string) map[string]photo {
	found := map[string]photo{}
	slices.Sort(files)
	for some := range slices.Chunk(slices.Compact(files), 50) {
		if err := o.describe(ctx, some, found); err != nil {
			slog.Warn("photos of sights not found", "error", err)
		}
	}
	return found
}

func (o options) describe(ctx context.Context, files []string, found map[string]photo) error {
	var answer struct {
		Query struct {
			Pages map[string]struct {
				Title string `json:"title"`
				Info  []struct {
					URL   string `json:"url"`
					Thumb string `json:"thumburl"`
					Page  string `json:"descriptionurl"`
					Meta  map[string]struct {
						Value any `json:"value"`
					} `json:"extmetadata"`
				} `json:"imageinfo"`
			} `json:"pages"`
		} `json:"query"`
	}
	query := url.Values{"action": {"query"}, "format": {"json"}, "prop": {"imageinfo"}, "titles": {"File:" + strings.Join(files, "|File:")}, "iiprop": {"url|extmetadata"},
		"iiurlwidth": {strconv.Itoa(o.width())}}
	if _, err := o.send(ctx, http.MethodGet, strings.TrimRight(o.commons(), "/")+"/w/api.php?"+query.Encode(), "", nil, 30*time.Second, &answer); err != nil {
		return err
	}
	for _, page := range answer.Query.Pages {
		if len(page.Info) == 0 {
			continue
		}
		i := page.Info[0]
		meta := func(key string) string { text, _ := i.Meta[key].Value.(string); return text }
		p := photo{i.Thumb, i.Page, plain(meta("Artist")), plain(meta("LicenseShortName")), meta("LicenseUrl")}
		if p.url == "" {
			p.url = i.URL
		}
		if p.url != "" && p.license != "" {
			found[strings.TrimPrefix(page.Title, "File:")] = p
		}
	}
	return nil
}

var tag = regexp.MustCompile(`<[^>]*>`)

// plain is the text in a piece of HTML.
func plain(text string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tag.ReplaceAllString(text, " "))), " ")
}

// Image is a photo as it is sent to the browser.
type Image struct {
	ContentType                       string
	Bytes                             []byte
	Author, License, LicenseURL, Page string
}

// loader does not follow redirects, which could lead anywhere.
type loader struct{ http.Client }

func newLoader() *loader {
	return &loader{http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// download only talks to the servers of Wikimedia, whatever address an answer has, and only accepts photos.
func (s *Service) download(ctx context.Context, o options, p photo) (*Image, error) {
	const most = 2 << 20
	u, err := url.Parse(p.url)
	if err != nil || u.Scheme != "https" || !slices.Contains(s.hosts, strings.ToLower(u.Host)) {
		return nil, errors.New("the photo is not at Wikimedia")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, p.url, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", o.userAgent())
	response, err := s.loader.Do(r)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	kind, _, _ := strings.Cut(strings.ToLower(response.Header.Get("Content-Type")), ";")
	if kind = strings.TrimSpace(kind); response.StatusCode/100 != 2 || !slices.Contains([]string{"image/jpeg", "image/png", "image/webp"}, kind) {
		return nil, fmt.Errorf("HTTP %d with %q", response.StatusCode, kind)
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, most+1))
	if err != nil {
		return nil, err
	}
	if len(content) == 0 || len(content) > most {
		return nil, fmt.Errorf("the photo has %d bytes or more", len(content))
	}
	return &Image{kind, content, p.author, p.license, p.licenseURL, p.page}, nil
}

// tested is what came out of asking both servers.
//
//openapi:schema PoiTestResponse
type tested struct {
	Success         bool    `json:"success"`
	Wikidata        bool    `json:"wikidataSuccess"`
	WikidataAddress string  `json:"wikidataEndpoint"`
	WikidataDetail  *string `json:"wikidataDetail"`
	Commons         bool    `json:"commonsSuccess"`
	CommonsAddress  string  `json:"commonsEndpoint"`
	CommonsDetail   *string `json:"commonsDetail"`
}

func (s *Service) test(ctx context.Context) (*tested, error) {
	o, err := s.options(ctx)
	if err != nil {
		return nil, err
	}
	t := &tested{WikidataAddress: o.wikidata(), CommonsAddress: o.commons()}
	var anything any
	switch status, err := o.ask(ctx, "SELECT ?item WHERE { ?item wdt:P31 wd:Q5 } LIMIT 1", 20*time.Second, &anything); {
	case err == nil || status/100 == 2:
		t.Wikidata = true
	case status > 0:
		t.WikidataDetail = new(fmt.Sprintf("Wikidata returned HTTP %d", status))
	default:
		t.WikidataDetail = new("Could not reach Wikidata: " + err.Error())
	}
	var about struct {
		Query struct {
			General map[string]any `json:"general"`
		} `json:"query"`
	}
	switch status, err := o.send(ctx, http.MethodGet, strings.TrimRight(o.commons(), "/")+"/w/api.php?action=query&meta=siteinfo&format=json", "", nil, 15*time.Second, &about); {
	case status == 0:
		t.CommonsDetail = new("Could not reach Commons: " + err.Error())
	case err != nil || about.Query.General == nil:
		t.CommonsDetail = new(fmt.Sprintf("Commons did not return API metadata (HTTP %d)", status))
	default:
		t.Commons = true
	}
	t.Success = t.Wikidata && t.Commons
	return t, nil
}
