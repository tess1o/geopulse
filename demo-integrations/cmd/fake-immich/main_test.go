package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func search(t *testing.T, library *Library, body string) (int, []string) {
	t.Helper()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/search/metadata", strings.NewReader(body))
	(&server{}).searchMetadata(recorder, request, library)
	var response struct {
		Assets struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		} `json:"assets"`
	}
	json.NewDecoder(recorder.Body).Decode(&response)
	var ids []string
	for _, item := range response.Assets.Items {
		ids = append(ids, item.ID)
	}
	return recorder.Code, ids
}

func albumIDs(album *Album) map[string]bool {
	ids := map[string]bool{}
	for _, asset := range album.Assets {
		ids[asset.ID] = true
	}
	return ids
}

func TestSearchByAlbumReturnsOnlyAssetsInEveryListedAlbum(t *testing.T) {
	kyiv, _ := time.LoadLocation("Europe/Kyiv")
	_, library, _ := testLibrary(t, kyiv)
	if len(library.Albums) < 2 {
		t.Fatalf("expected at least two albums, got %d", len(library.Albums))
	}
	first, second := library.Albums[0], library.Albums[1]

	status, ids := search(t, library, `{"albumIds":["`+first.ID+`"],"size":1000}`)
	if status != http.StatusOK || len(ids) != len(first.Assets) {
		t.Fatalf("one album: status %d, %d assets, want %d", status, len(ids), len(first.Assets))
	}
	for _, id := range ids {
		if !albumIDs(first)[id] {
			t.Fatalf("asset %s is not in album %s", id, first.Name)
		}
	}

	want := 0
	for id := range albumIDs(first) {
		if albumIDs(second)[id] {
			want++
		}
	}
	t.Logf("%s and %s share %d of %d and %d assets", first.Name, second.Name, want, len(first.Assets), len(second.Assets))
	status, ids = search(t, library, `{"albumIds":["`+first.ID+`","`+second.ID+`"],"size":1000}`)
	if status != http.StatusOK || len(ids) != want {
		t.Fatalf("two albums: status %d, %d assets, want the %d in both", status, len(ids), want)
	}

	if status, all := search(t, library, `{"size":1000}`); status != http.StatusOK || len(all) != len(library.Assets) {
		t.Fatalf("no album filter: status %d, %d assets, want all %d", status, len(all), len(library.Assets))
	}
}

func TestSearchByUnknownAlbumIsRejected(t *testing.T) {
	kyiv, _ := time.LoadLocation("Europe/Kyiv")
	_, library, _ := testLibrary(t, kyiv)

	status, ids := search(t, library, `{"albumIds":["00000000-0000-4000-8000-000000000000"]}`)
	if status != http.StatusBadRequest || len(ids) != 0 {
		t.Fatalf("unknown album: status %d with %d assets, want 400 and none", status, len(ids))
	}
}

func TestAlbumDoesNotListAssetsLikeImmich3(t *testing.T) {
	kyiv, _ := time.LoadLocation("Europe/Kyiv")
	_, library, _ := testLibrary(t, kyiv)
	album := albumJSON(library.Albums[0], library.Owner)

	if _, listed := album["assets"]; listed {
		t.Fatal("album response lists assets; Immich 3.x only sends assetCount")
	}
	if album["assetCount"] != len(library.Albums[0].Assets) {
		t.Fatalf("assetCount %v, want %d", album["assetCount"], len(library.Albums[0].Assets))
	}
}
