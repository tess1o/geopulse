package digest

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/statistics"
)

//go:embed fonts/NotoSans-Regular.ttf
var regularFont []byte

//go:embed fonts/NotoSans-SemiBold.ttf
var boldFont []byte

var (
	ink    = color{30, 41, 59}
	muted  = color{100, 116, 139}
	blue   = color{37, 99, 235}
	green  = color{16, 185, 129}
	amber  = color{245, 158, 11}
	violet = color{139, 92, 246}
	red    = color{239, 68, 68}
	white  = color{255, 255, 255}
	card   = color{248, 250, 252}
	pale   = color{219, 234, 254}
	accent = [...]color{blue, amber, green, violet}
)

const margin = 42

// String is the period in names of files.
func (p Period) String() string {
	if p.Month == nil {
		return strconv.Itoa(p.Year)
	}
	return fmt.Sprintf("%d-%02d", p.Year, *p.Month)
}

func (p Period) title() string {
	if p.Month == nil {
		return strconv.Itoa(p.Year)
	}
	return fmt.Sprint(time.Month(*p.Month), " ", p.Year)
}

// PDF draws the digest on one page, and on a second one when there are places, milestones or photos.
func (s *Service) PDF(ctx context.Context, userID uuid.UUID, p Period, withPhotos bool) ([]byte, error) {
	d, who, err := s.read(ctx, userID, p)
	if err != nil {
		return nil, err
	}
	var pictures []picture
	if withPhotos {
		pictures = s.pictures(ctx, userID, p, who.Zone)
	}
	return draw(d, who, pictures)
}

func draw(d *Digest, who *reader, pictures []picture) ([]byte, error) {
	doc, err := newDocument(regularFont, boldFont)
	if err != nil {
		return nil, err
	}
	r := report{doc, d, who}
	doc.addPage()
	r.header()
	r.cards()
	r.highlights()
	r.movements()
	r.trend()
	r.footer(1)
	if len(d.TopPlaces) > 0 || len(d.Milestones) > 0 || len(pictures) > 0 {
		doc.addPage()
		r.pictures(pictures, r.places())
		r.footer(2)
	}
	var out bytes.Buffer
	err = doc.write(&out)
	return out.Bytes(), err
}

type report struct {
	*document
	*Digest
	who *reader
}

func (r *report) header() {
	r.box(0, 0, pageWidth, 152, 0, blue)
	r.text("GEOPULSE REWIND", margin, 58, 10, bold, pale)
	r.text(r.Period.title(), margin, 98, 28, bold, white)
	r.text(fmt.Sprintf("%s  ·  %d trips  ·  %d active days", r.distance(r.Metrics.Distance), r.Metrics.Trips, r.Metrics.ActiveDays), margin, 123, 11, regular, pale)
}

func (r *report) footer(page int) {
	r.text("GeoPulse · Your private location story", margin, pageHeight-30, 8, regular, muted)
	r.textRight(fmt.Sprint("Page ", page), pageWidth-margin, pageHeight-30, 8, regular, muted)
}

func (r *report) cards() {
	const top, gap = 190, 10
	const width = (pageWidth - 2*margin - 3*gap) / 4
	for i, c := range [...]struct {
		name, value string
		icon        [][4]float64 // lines from the middle
	}{
		{"DISTANCE", r.distance(r.Metrics.Distance), [][4]float64{{0, -4, 0, 4}, {-4, 0, 4, 0}}},
		{"TRIPS", strconv.Itoa(r.Metrics.Trips), [][4]float64{{-4, 1, 4, 1}, {-4, -2, 4, -2}, {-4, 1, -4, -2}, {4, 1, 4, -2}, {-3, 3, 3, 3}}},
		{"ACTIVE DAYS", strconv.Itoa(r.Metrics.ActiveDays), [][4]float64{{-4, -4, 4, -4}, {-4, 4, 4, 4}, {-4, -4, -4, 4}, {4, -4, 4, 4}, {-4, -1, 4, -1}}},
		{"CITIES", strconv.Itoa(r.Metrics.Cities), [][4]float64{{-4, -4, -4, 4}, {0, -4, 0, 1}, {4, -4, 4, 3}}},
	} {
		x := margin + float64(i)*(width+gap)
		r.box(x, top, width, 76, 5, card)
		r.box(x, top, width, 4, 0, accent[i])
		r.icon(x+14, top+25, 7, accent[i], c.icon)
		r.text(c.name, x+31, top+21, 7, bold, muted)
		r.text(c.value, x+12, top+56, 19, bold, ink)
	}
}

func (r *report) highlights() {
	const top = 300
	r.text("Standout moments", margin, top, 14, bold, ink)
	type moment struct {
		name, text string
		icon       [][4]float64
	}
	var moments []moment
	if t := r.Highlights.LongestTrip; t != nil {
		moments = append(moments, moment{"Longest trip", r.distance(t.Distance) + " · " + r.date(t.Date), [][4]float64{{-3, 2, 0, -2}, {0, -2, 3, 2}}})
	}
	if v := r.Highlights.MostVisited; v != nil {
		moments = append(moments, moment{"Most visited", fmt.Sprintf("%s · %d visits", v.Name, v.Visits), [][4]float64{{0, 3, 0, -3}, {-2, -1, 0, -3}, {2, -1, 0, -3}}})
	}
	if b := r.Highlights.BusiestDay; b != nil {
		moments = append(moments, moment{"Busiest day", fmt.Sprintf("%d trips · %s", b.Trips, r.date(b.Date)), [][4]float64{{1, -4, -2, 0}, {-2, 0, 1, 0}, {1, 0, -1, 4}}})
	}
	if len(moments) == 0 {
		r.text("No standout moments recorded for this period.", margin, top+28, 10, regular, muted)
	}
	const width = (pageWidth - 2*margin - 20) / 3
	for i, m := range moments {
		x := margin + float64(i)*(width+10)
		r.box(x, top+14, width, 46, 5, color{239, 246, 255})
		r.icon(x+13, top+31, 5, accent[i], m.icon)
		r.text(m.name, x+28, top+33, 8, bold, blue)
		r.text(shorten(m.text, 31), x+12, top+51, 9, regular, ink)
	}
}

func (r *report) movements() {
	const top = 396
	r.text("How you moved", margin, top, 14, bold, ink)
	type movement struct {
		name   string
		meters float64
		color  color
	}
	m := r.Metrics
	all := slices.DeleteFunc([]movement{{"Car", m.Car, blue}, {"Walk", m.Walk, green}, {"Bicycle", m.Bicycle, amber}, {"Running", m.Running, violet}, {"Train", m.Train, muted}, {"Flight", m.Flight, red},
		{"Motorcycle", m.Motorcycle, color{217, 70, 239}}, {"Public transport", m.PublicTransport, color{20, 184, 166}}, {"Boat", m.Boat, color{14, 165, 233}}},
		func(m movement) bool { return m.meters <= 0 })
	total := 0.0
	for _, m := range all {
		total += m.meters
	}
	x, legendX, legendY := float64(margin), float64(margin), float64(top+47)
	for _, m := range all {
		width := max(3, (pageWidth-2*margin)*m.meters/total)
		r.box(x, top+16, width, 11, 0, m.color)
		x += width
		label := m.name + " " + r.distance(m.meters)
		space := r.width(label, 8, regular) + 25
		if legendX+space > pageWidth-margin+14 {
			legendX, legendY = margin, legendY+13
		}
		r.legend(label, legendX, legendY, m.color)
		legendX += space
	}
}

func (r *report) legend(label string, x, y float64, c color) {
	r.box(x, y-2, 7, 7, 2, c)
	r.text(label, x+11, y+5, 8, regular, muted)
}

// trend has bars for cars and walks, or for two other ways to move when there is neither.
func (r *report) trend() {
	const top, left, bottom, height = 487, margin + 34, pageHeight - 112, 188
	const width = pageWidth - margin - left
	r.text("Distance over time", margin, top, 14, bold, ink)
	type series struct {
		name  string
		chart statistics.Chart
		color color
	}
	var shown []series
	add := func(movement, name string, c color) {
		if chart := r.Activity.Charts[movement]; slices.ContainsFunc(chart.Data, func(km float64) bool { return km > 0 }) {
			shown = append(shown, series{name, chart, c})
		}
	}
	add("CAR", "Drive", blue)
	add("WALK", "Walk", green)
	if len(shown) == 0 {
		for _, movement := range slices.Sorted(maps.Keys(r.Activity.Charts)) {
			if len(shown) < 2 {
				add(movement, movement[:1]+strings.ToLower(strings.ReplaceAll(movement[1:], "_", " ")), accent[len(shown)])
			}
		}
	}
	if len(shown) == 0 {
		r.text("No activity chart data for this period.", margin, top+28, 10, regular, muted)
		return
	}
	legendX := float64(margin + 138)
	highest := 1.0
	var days []string // of all series, which may lack weeks
	labels := map[string]string{}
	for _, s := range shown {
		r.legend(s.name, legendX, top-4, s.color)
		legendX += r.width(s.name, 8, regular) + 27
		for i, day := range s.chart.SortKeys {
			highest = max(highest, r.converted(s.chart.Data[i]))
			if labels[day] == "" {
				days, labels[day] = append(days, day), s.chart.Labels[i]
			}
		}
	}
	slices.Sort(days)
	for tick := range 5 {
		y := bottom - height*float64(tick)/4
		r.line(left, y, left+width, y, 1, color{226, 232, 240})
		r.textRight(r.amount(highest*float64(tick)/4), left-7, y+3, 6.5, regular, muted)
	}
	slot := width / float64(len(days))
	group := max(8, slot-8)
	bar := max(3, group/float64(len(shown))-2)
	for i, day := range days {
		x := left + float64(i)*slot + (slot-group)/2
		r.textCenter(shorten(labels[day], 10), x+group/2, bottom+13, 7, regular, muted)
		for j, s := range shown {
			at := slices.Index(s.chart.SortKeys, day)
			if at < 0 || s.chart.Data[at] <= 0 {
				continue
			}
			value := r.converted(s.chart.Data[at])
			tall := max(2, value/highest*(height-10))
			barX := x + float64(j)*(bar+2)
			r.box(barX, bottom-tall, bar, tall, 2, s.color)
			r.text(r.amount(value), barX, bottom-tall-4, 6.5, bold, s.color)
		}
	}
}

// places returns where the space below begins.
func (r *report) places() float64 {
	const width = (pageWidth - 2*margin - 14) / 2
	r.text("Places and milestones", margin, margin, 14, bold, ink)
	r.text("Top places", margin, margin+32, 13, bold, ink)
	y := float64(margin + 70)
	for i, p := range r.TopPlaces {
		r.box(margin, y-4, width, 32, 4, card)
		r.box(margin+10, y+6, 14, 14, 7, pale)
		r.textCenter(strconv.Itoa(i+1), margin+17, y+16, 7, bold, blue)
		r.text(shorten(p.Name, 27), margin+32, y+15, 9, regular, ink)
		r.textRight(fmt.Sprint(p.Visits, " visits"), margin+width-10, y+15, 8, regular, muted)
		y += 38
	}
	end := y
	if len(r.Milestones) == 0 {
		return end
	}
	const x = margin + width + 14
	r.text("Milestones", x, margin+32, 13, bold, ink)
	y = margin + 71
	for _, m := range r.Milestones[:min(len(r.Milestones), 4)] {
		r.box(x, y-5, width, 39, 4, color{255, 251, 235})
		r.box(x+10, y+8, 12, 12, 6, amber)
		r.text(shorten(m.Title.Fallback, 27), x+30, y+13, 9, bold, ink)
		r.text(shorten(m.Description.Fallback, 35), x+30, y+27, 7.5, regular, muted)
		y += 42
	}
	return max(end, y)
}

func (r *report) distance(meters float64) string { return r.amount(r.converted(meters / 1000)) }

func (r *report) converted(km float64) float64 {
	if r.who.Miles {
		return km / 1.609344
	}
	return km
}

func (r *report) amount(value float64) string {
	unit := "km"
	if r.who.Miles {
		unit = "mi"
	}
	if value >= 100 {
		return fmt.Sprintf("%.0f %s", math.Floor(value+0.5), unit)
	}
	return fmt.Sprintf("%.1f %s", math.Floor(value*10+0.5)/10, unit)
}

func (r *report) date(t time.Time) string {
	layout := map[string]string{"DMY": "02/01/2006", "DMY_DOT": "02.01.2006", "YMD": time.DateOnly}[strings.ToUpper(r.who.DateFormat)]
	if layout == "" {
		layout = "01/02/2006"
	}
	return t.In(r.who.Zone).Format(layout)
}

func shorten(text string, most int) string {
	letters := []rune(text)
	if len(letters) <= most {
		return text
	}
	return string(letters[:most-1]) + "…"
}
