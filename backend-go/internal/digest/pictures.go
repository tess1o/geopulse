package digest

import (
	"bytes"
	"context"
	"errors"
	"image"
	imagecolor "image/color"
	_ "image/jpeg" // reads the size of photos
	"io"
	"log/slog"
	"math"
	"slices"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/immich"
)

const (
	mostPictures  = 6
	photosLooked  = 250
	photoTimeout  = 15 * time.Second
	mostPhotoSize = 20 << 20 // bytes
	rowHeight     = 120      // points, about
	pictureGap    = 8
)

type picture struct {
	file  []byte
	ratio float64 // width by height
}

// pictures loads the best photos of a period. The report does without those that cannot be loaded.
func (s *Service) pictures(ctx context.Context, userID uuid.UUID, p Period, zone *time.Location) (pictures []picture) {
	from, next := p.days(zone)
	searching, stop := context.WithTimeout(ctx, photoTimeout)
	found, err := s.photos.Search(searching, userID, immich.Query{From: from, To: next.Add(-time.Nanosecond)})
	stop()
	if err != nil {
		slog.Info("no photos in the report", "user", userID, "error", err)
		return nil
	}
	for _, photo := range memories(found.List[:min(len(found.List), photosLooked)], zone) {
		if picture, err := s.load(ctx, userID, photo.ID); err != nil {
			slog.Info("a photo is missing in the report", "photo", photo.ID, "error", err)
		} else {
			pictures = append(pictures, *picture)
		}
	}
	return pictures
}

func (s *Service) load(ctx context.Context, userID uuid.UUID, id string) (*picture, error) {
	ctx, stop := context.WithTimeout(ctx, photoTimeout)
	defer stop()
	content, err := s.photos.Open(ctx, userID, id, immich.Preview)
	if err != nil {
		return nil, err
	}
	defer content.Close()
	file, err := io.ReadAll(io.LimitReader(content, mostPhotoSize))
	if err != nil {
		return nil, err
	}
	size, _, err := image.DecodeConfig(bytes.NewReader(file))
	if err != nil {
		return nil, err
	}
	if size.ColorModel != imagecolor.YCbCrModel && size.ColorModel != imagecolor.GrayModel {
		return nil, errors.New("not an RGB or gray photo")
	}
	return &picture{file, float64(size.Width) / float64(size.Height)}, nil
}

// memories chooses the best photo of each day, and of these some that are spread over the period.
func memories(photos []immich.Photo, zone *time.Location) []immich.Photo {
	type best struct {
		photo immich.Photo
		score int
	}
	days := map[string]best{}
	var undated []immich.Photo
	for _, p := range photos {
		score, usable := quality(&p)
		switch {
		case !usable:
		case p.TakenAt.IsZero():
			undated = append(undated, p)
		default:
			day := p.TakenAt.In(zone).Format(time.DateOnly)
			if b, known := days[day]; !known || score > b.score {
				days[day] = best{p, score}
			}
		}
	}
	var names []string
	for day := range days {
		names = append(names, day)
	}
	slices.Sort(names)
	var chosen []immich.Photo
	for _, day := range names {
		chosen = append(chosen, days[day].photo)
	}
	if len(chosen) == 0 {
		chosen = undated
	}
	if len(chosen) <= mostPictures {
		return chosen
	}
	spread := make([]immich.Photo, mostPictures)
	for i := range spread {
		spread[i] = chosen[int(math.Floor(float64(i*(len(chosen)-1))/(mostPictures-1)+.5))]
	}
	return spread
}

// quality is higher for favorites and photos with a rating. Small and very wide or high ones, such as screenshots, are not used.
func quality(p *immich.Photo) (score int, usable bool) {
	if p.Favorite != nil && *p.Favorite {
		score = 100
	}
	if p.Rating != nil {
		score += max(0, *p.Rating) * 20
	}
	if p.Width == nil || p.Height == nil || *p.Width <= 0 || *p.Height <= 0 {
		return score, true
	}
	ratio := float64(*p.Width) / float64(*p.Height)
	return score + 5, min(*p.Width, *p.Height) >= 480 && ratio >= 0.45 && ratio <= 2.25
}

// rows puts pictures into rows of about the same height, each as wide as the page.
func rows(pictures []picture, width float64) (all [][]picture) {
	sum := func(row []picture) (ratio float64) {
		for _, p := range row {
			ratio += p.ratio
		}
		return ratio
	}
	count := max(1, int(math.Ceil(sum(pictures)*rowHeight/width)))
	begin := 0
	for i := range pictures {
		rest, rowsLeft := len(pictures)-i-1, count-len(all)-1
		if rowsLeft > 0 && sum(pictures[begin:i+1]) >= sum(pictures)/float64(count) && rest >= rowsLeft {
			all, begin = append(all, pictures[begin:i+1]), i+1
		}
	}
	return append(all, pictures[begin:])
}

func (r *report) pictures(pictures []picture, y float64) {
	if len(pictures) == 0 {
		return
	}
	const width = pageWidth - 2*margin
	r.text("Photo moments", margin, y+18, 13, bold, ink)
	y += 34
	for _, row := range rows(pictures, width) {
		var ratio float64
		for _, p := range row {
			ratio += p.ratio
		}
		height := (width - pictureGap*float64(len(row)-1)) / ratio
		x := float64(margin)
		for _, p := range row {
			r.image(p.file, x, y, p.ratio*height, height)
			x += p.ratio*height + pictureGap
		}
		y += height + pictureGap
	}
}
