// Package home serves the texts of the home page: tips, and what is new. They are files that come with each release.
package home

import (
	"cmp"
	"embed"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

//go:embed *.json
var files embed.FS

//openapi:schema Tip
type tip struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Icon        string   `json:"icon"`
	Links       []link   `json:"links"`
	Audiences   []string `json:"audiences"` // admin, non_admin or all
}

//openapi:schema TipLink
type link struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

//openapi:schema WhatsNewItem
type news struct {
	Version    string   `json:"version"`
	Title      string   `json:"title"`
	Highlights []string `json:"highlights"`
	ReleaseURL string   `json:"releaseUrl"`
}

//openapi:schema HomeContentResponse
type content struct {
	Tips []tip  `json:"tips"`
	News []news `json:"whatsNew"`
	Meta meta   `json:"meta"`
}

//openapi:schema Meta
type meta struct {
	Source    string `json:"source"`
	UpdatedAt string `json:"updatedAt"`
}

const usual = "en"

// load reads the files. A mistake in one of them is a mistake in the release, which a test finds.
func load() (tips map[string][]tip, all []news, err error) {
	tips = map[string][]tip{}
	names, err := files.ReadDir(".")
	if err != nil {
		return nil, nil, err
	}
	for _, f := range names {
		text, err := files.ReadFile(f.Name())
		if err != nil {
			return nil, nil, err
		}
		if f.Name() == "whats_new.json" {
			if err := json.Unmarshal(text, &all); err != nil {
				return nil, nil, fmt.Errorf("%s: %w", f.Name(), err)
			}
			continue
		}
		language := cmp.Or(strings.TrimPrefix(strings.TrimSuffix(strings.TrimPrefix(f.Name(), "home-content"), ".json"), "_"), usual)
		var c content
		if err := json.Unmarshal(text, &c); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", f.Name(), err)
		}
		for i := range c.Tips {
			t := &c.Tips[i]
			t.Icon = cmp.Or(t.Icon, "pi pi-lightbulb")
			if t.Links == nil {
				t.Links = []link{}
			}
			if len(t.Audiences) == 0 {
				t.Audiences = []string{"all"}
			}
		}
		tips[language] = c.Tips
	}
	for i := range all {
		n := &all[i]
		n.Title = cmp.Or(n.Title, "GeoPulse "+n.Version)
		n.ReleaseURL = cmp.Or(n.ReleaseURL, "https://github.com/tess1o/geopulse/releases")
		n.Highlights = slices.DeleteFunc(n.Highlights, func(s string) bool { return strings.TrimSpace(s) == "" })
	}
	return tips, all, nil
}

type localeQuery struct{ Locale string }

func (q *localeQuery) Read(p *web.Parameters) {
	p.Query("locale", &q.Locale, "UI locale for translated tips (e.g. en, uk); defaults to en")
}

type handler struct {
	tips  map[string][]tip
	news  []news
	begun string
}

func Routes(r *web.Router) error {
	tips, all, err := load()
	if err != nil {
		return err
	}
	h := handler{tips, all, time.Now().UTC().Format(time.RFC3339Nano)}
	api := r.API("Home")
	api.Public("GET /home-content", "HomeContentResource_getHomeContent", h.content, web.Internal)
	return nil
}

// Get home page content
//
// Returns the tips and "What's new" release highlights shown on the GeoPulse home page, translated to the given locale.
func (h handler) content(_ *http.Request, q localeQuery) (content, error) {
	language := strings.ToLower(strings.TrimSpace(q.Locale))
	language, _, _ = strings.Cut(strings.ReplaceAll(language, "_", "-"), "-")
	if len(h.tips[language]) == 0 {
		language = usual
	}
	return content{h.tips[language], h.news, meta{"bundled", h.begun}}, nil
}
