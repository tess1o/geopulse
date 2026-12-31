package system

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

type latestRelease struct {
	version     string
	url         string
	publishedAt *string
	fetchedAt   time.Time
}

const mostAnswer = 1 << 20

func fetchLatest(ctx context.Context, v settings.Values) (*latestRelease, error) {
	timeout := v.Int("system.version-check.connect-timeout-seconds") + v.Int("system.version-check.read-timeout-seconds")
	ctx, cancel := context.WithTimeout(ctx, time.Duration(max(1, timeout))*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, v.String("system.version-check.github-api-url"), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "GeoPulse-Version-Check")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub returned status %d", response.StatusCode)
	}
	var release struct {
		TagName     string  `json:"tag_name"`
		HTMLURL     string  `json:"html_url"`
		PublishedAt *string `json:"published_at"`
	}
	if err := json.UnmarshalRead(io.LimitReader(response.Body, mostAnswer), &release); err != nil {
		return nil, err
	}
	return &latestRelease{strings.TrimPrefix(strings.ToLower(release.TagName), "v"), cmp.Or(release.HTMLURL, v.String("system.version-check.release-url")), release.PublishedAt, time.Now()}, nil
}

// tested is what came out of asking a server.
type tested struct {
	Success  bool    `json:"success"`
	Endpoint string  `json:"endpoint"`
	Detail   *string `json:"detail"`
}

// testPanoramax looks for a map with the photos in what the server says about itself.
func testPanoramax(ctx context.Context, address string) tested {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	failed := func(why string) tested { return tested{false, address, &why} }
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return failed("Could not reach Panoramax endpoint: " + err.Error())
	}
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		if e, ok := errors.AsType[*url.Error](err); ok {
			err = e.Err // the address is shown anyway
		}
		return failed("Could not reach Panoramax endpoint: " + err.Error())
	}
	defer response.Body.Close()
	var catalog struct {
		Links []struct {
			Rel string `json:"rel"`
		} `json:"links"`
	}
	if response.StatusCode/100 == 2 && json.UnmarshalRead(io.LimitReader(response.Body, mostAnswer), &catalog) == nil {
		for _, link := range catalog.Links {
			if link.Rel == "xyz" {
				return tested{true, address, nil}
			}
		}
	}
	return failed("No Panoramax vector-tile link found")
}
