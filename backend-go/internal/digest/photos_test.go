package digest_test

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// The report has the photos that are JPEG files in color or gray, and does without all others.
func TestPhotosInTheReport(t *testing.T) {
	f := winter(t)
	encode := func(write func(io.Writer, image.Image) error, i image.Image) []byte {
		var b bytes.Buffer
		if err := write(&b, i); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	asJPEG := func(w io.Writer, i image.Image) error { return jpeg.Encode(w, i, nil) }
	colored, gray := image.NewRGBA(image.Rect(0, 0, 30, 20)), image.NewGray(image.Rect(0, 0, 20, 20))
	colored.Set(0, 0, color.RGBA{0x25, 0x63, 0xeb, 0xff})
	files := [][]byte{encode(asJPEG, colored), encode(asJPEG, gray), encode(png.Encode, colored), []byte("no picture"), nil}
	id := func(i int) string { return fmt.Sprintf("c%07d-0000-4000-8000-000000000000", i) }
	var photos []testkit.M
	for i := range files {
		photos = append(photos, testkit.M{"id": id(i), "type": "IMAGE", "originalFileName": "photo", "fileCreatedAt": fmt.Sprintf("2026-02-%02dT12:00:00Z", i+10), "localDateTime": fmt.Sprintf("2026-02-%02dT12:00:00Z", i+10)})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/search/") {
			w.Header().Set("Content-Type", "application/json")
			_ = json.MarshalWrite(w, testkit.M{"assets": testkit.M{"items": photos, "nextPage": nil}})
			return
		}
		for i, file := range files {
			if strings.Contains(r.URL.Path, id(i)) && file != nil {
				_, _ = w.Write(file)
				return
			}
		}
		w.WriteHeader(404)
	}))
	t.Cleanup(server.Close)
	f.User.Put("/integrations/immich", testkit.M{"serverUrl": server.URL, "apiKey": "key", "enabled": true})
	pdf := func(more string) []byte {
		return f.User.Get("/digests/pdf?viewMode=monthly&year=2026&month=2" + more).Want(200).Body
	}
	const filter = "/DCTDecode"
	if n := bytes.Count(pdf(""), []byte(filter)); n != 0 {
		t.Errorf("%d photos although nobody asked for them", n)
	}
	with := pdf("&includePhotos=true")
	if n := bytes.Count(with, []byte(filter)); n != 2 || !bytes.Contains(with, files[0]) || !bytes.Contains(with, files[1]) {
		t.Errorf("%d photos in the report", n)
	}
}
