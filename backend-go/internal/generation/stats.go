package generation

import (
	"math"
	"slices"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

const (
	lowAccuracy      = 50.0         // meters; less accurate points are counted
	maxWeight        = 300 * second // a point stands for at most this much time
	sustainedFor     = 30 * second  // a speed counts as reached when it was held this long
	altitudeWindow   = 60 * second
	maxAltitudeSpan  = 10 * minute
	minAltitudes     = 10
	altitudeEndCount = 3
)

// SpeedStats summarizes the speeds a device recorded during a trip, in m/s.
type SpeedStats struct {
	Known       bool
	Avg, Max    float64
	Variance    float64
	LowAccuracy int
}

func speedStats(points []Point) SpeedStats {
	if slices.ContainsFunc(points, func(p Point) bool { return p.Speed < 0 }) {
		points = slices.DeleteFunc(slices.Clone(points), func(p Point) bool { return p.Speed < 0 })
	}
	if len(points) == 0 {
		return SpeedStats{}
	}
	s := SpeedStats{Known: true}
	timed := points[len(points)-1].Time > points[0].Time
	total, sum := 0.0, 0.0
	for i := range points {
		w := weight(points, i, timed)
		total += w
		sum += w * points[i].Speed
		if points[i].Accuracy > lowAccuracy {
			s.LowAccuracy++
		}
	}
	s.Avg = sum / total
	for i := range points {
		d := points[i].Speed - s.Avg
		s.Variance += weight(points, i, timed) * d * d
	}
	s.Variance /= total
	s.Max = sustainedMax(points)
	return s
}

// weight is the time a point stands for: half of the intervals to its neighbors. Without times all count the same.
func weight(points []Point, i int, timed bool) float64 {
	if !timed {
		return 1
	}
	w := 0.0
	if i > 0 {
		w = interval(&points[i-1], &points[i]) / 2
	}
	if i < len(points)-1 {
		w += interval(&points[i], &points[i+1]) / 2
	}
	return w
}

func interval(a, b *Point) float64 { return min(max(b.Time-a.Time, 0), maxWeight).fraction() }

// sustainedMax is the highest speed that was held for a while, which leaves out spikes.
func sustainedMax(points []Point) float64 {
	highest := 0.0
	for i := range points {
		highest = max(highest, points[i].Speed)
	}
	if len(points) < 3 {
		return highest
	}
	sustained := -1.0
	for i := range points {
		end := points[i].Time + sustainedFor
		held, j := points[i].Speed, i+1
		for ; j < len(points); j++ {
			held = min(held, points[j].Speed)
			if points[j].Time >= end {
				break
			}
		}
		if j == len(points) {
			break // the trip ends before this window does
		}
		sustained = max(sustained, held)
	}
	if sustained < 0 {
		return highest
	}
	return sustained
}

// AltitudeStats tells a flight from a drive when the speed alone does not.
type AltitudeStats struct {
	Height        pg.Float // meters above the start or end, held for a quarter of the time
	VerticalSpeed pg.Float // 90th percentile, m/s
	Samples       *int     // points with an altitude; nil when nobody has counted them
}

func (o *options) altitudeStats(points []Point) AltitudeStats {
	usable, accurate := 0, 0
	for i := range points {
		if o.accurate(&points[i]) {
			accurate++
			if hasAltitude(&points[i]) {
				usable++
			}
		}
	}
	stats := AltitudeStats{Samples: &usable}
	if usable < minAltitudes || usable*2 < accurate {
		return stats
	}
	times, raw := make([]Micros, 0, usable), make([]float64, 0, usable)
	for i := range points {
		if p := &points[i]; o.accurate(p) && hasAltitude(p) {
			times, raw = append(times, p.Time), append(raw, p.Altitude.V)
		}
	}
	altitudes := smooth(raw)
	ground := max(median(altitudes[:altitudeEndCount]), median(altitudes[usable-altitudeEndCount:]))
	height, ok := sustainedHeight(times, altitudes)
	if !ok {
		return stats
	}
	speed, ok := verticalSpeed(times, altitudes)
	if !ok {
		return stats
	}
	stats.Height = pg.Float{V: height - ground, Valid: true}
	stats.VerticalSpeed = pg.Float{V: speed, Valid: true}
	return stats
}

func hasAltitude(p *Point) bool {
	a := p.Altitude
	return a.Valid && a.V != 0 && !math.IsNaN(a.V) && !math.IsInf(a.V, 0)
}

// smooth replaces each value by the median of it and up to two neighbors on each side.
func smooth(values []float64) []float64 {
	result := make([]float64, len(values))
	for i := range values {
		result[i] = median(values[max(0, i-2):min(len(values), i+3)])
	}
	return result
}

// median of at most five values.
func median(values []float64) float64 {
	var sorted [5]float64
	n := copy(sorted[:], values)
	slices.Sort(sorted[:n])
	return sorted[n/2]
}

func sustainedHeight(times []Micros, altitudes []float64) (float64, bool) {
	weights, total := make([]float64, len(times)), 0.0
	order := make([]int, len(times))
	for i := range times {
		order[i] = i
		if i > 0 {
			half := min(max(times[i]-times[i-1], 0), maxWeight).fraction() / 2
			weights[i-1] += half
			weights[i] += half
			total += 2 * half
		}
	}
	if total <= 0 {
		return 0, false
	}
	slices.SortStableFunc(order, func(a, b int) int {
		switch {
		case altitudes[a] > altitudes[b]:
			return -1
		case altitudes[a] < altitudes[b]:
			return 1
		}
		return 0
	})
	reached := 0.0
	for _, i := range order {
		if reached += weights[i]; reached >= total*0.25 {
			return altitudes[i], true
		}
	}
	return altitudes[order[len(order)-1]], true
}

func verticalSpeed(times []Micros, altitudes []float64) (float64, bool) {
	speeds := make([]float64, 0, len(times))
	j := 0
	for i := range times {
		j = max(j, i+1)
		for j < len(times) && times[j]-times[i] < altitudeWindow {
			j++
		}
		if j == len(times) {
			break
		}
		if span := times[j] - times[i]; span <= maxAltitudeSpan {
			speeds = append(speeds, math.Abs(altitudes[j]-altitudes[i])/span.fraction())
		}
	}
	if len(speeds) == 0 {
		return 0, false
	}
	slices.Sort(speeds)
	return speeds[int(0.9*float64(len(speeds)-1))], true
}
