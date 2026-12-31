// Package metrics counts and measures what the backend does, and shows it in the format of Prometheus.
//
// The names are those of the Java backend, so that dashboards keep working. A nil *Registry ignores everything: features measure without asking whether
// somebody wants to know.
package metrics

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// buckets are the upper limits of durations, in seconds.
var buckets = []float64{.001, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 300, 1800}

type Registry struct {
	mu       sync.Mutex
	families map[string]*family
	sources  []source
}

type addSample = func(name, help string, value float64, labels ...string)

type source struct {
	kind string
	read func(addSample)
}

func NewRegistry() *Registry { return &Registry{families: map[string]*family{}} }

type family struct {
	kind   string // counter, gauge or histogram
	help   string
	series map[string]*series // by their labels as text
}

type series struct {
	value  float64  // or the sum of a histogram
	max    float64  // of a histogram
	count  uint64   // of a histogram
	counts []uint64 // by bucket
}

// Start skips reading the clock when this workload is not measured.
func (r *Registry) Start() time.Time {
	if r == nil {
		return time.Time{}
	}
	return time.Now()
}

// at returns a series. The caller holds the mutex. Labels are pairs of names and values.
func (r *Registry) at(kind, name, help string, labels []string) *series {
	f := r.families[name]
	if f == nil {
		f = &family{kind: kind, help: help, series: map[string]*series{}}
		r.families[name] = f
	}
	key := format(labels)
	s := f.series[key]
	if s == nil {
		s = &series{}
		if kind == "histogram" {
			s.counts = make([]uint64, len(buckets))
		}
		f.series[key] = s
	}
	return s
}

var escape = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

func format(labels []string) string {
	var parts []string
	for i := 0; i+1 < len(labels); i += 2 {
		parts = append(parts, labels[i]+`="`+escape.Replace(labels[i+1])+`"`)
	}
	return strings.Join(parts, ",")
}

// Add counts. The name ends with _total.
func (r *Registry) Add(name string, n int64, labels ...string) {
	if r == nil || n <= 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.at("counter", name, "", labels).value += float64(n)
}

// Set notes how much of something there is.
func (r *Registry) Set(name string, value float64, labels ...string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.at("gauge", name, "", labels).value = value
}

// Since measures how long something took. The name ends with _seconds.
func (r *Registry) Since(name string, begun time.Time, labels ...string) {
	if r == nil {
		return
	}
	seconds := time.Since(begun).Seconds()
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.at("histogram", name, "", labels)
	s.value += seconds
	s.max = max(s.max, seconds)
	s.count++
	for i, most := range buckets {
		if seconds <= most {
			s.counts[i]++
		}
	}
}

// Result is the usual label of how something ended.
func Result(err error) string {
	if err != nil {
		return "error"
	}
	return "success"
}

// Read asks for values when somebody looks at them.
func (r *Registry) Read(read func(addSample)) { r.read("gauge", read) }

func (r *Registry) read(kind string, read func(addSample)) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sources = append(r.sources, source{kind, read})
}

// ReadPool exposes the pgx pool statistics that have the same meaning as Agroal statistics.
func (r *Registry) ReadPool(pool *pg.Pool) {
	r.Read(func(add addSample) {
		stat := pool.Stat()
		add("agroal_available_count", "Open connections available to acquire", float64(stat.IdleConns()))
		millis := float64(stat.AcquireDuration()) / float64(time.Millisecond)
		add("agroal_blocking_time_total_milliseconds", "Total time acquiring a connection", millis)
		add("agroal_blocking_time_average_milliseconds", "Average time acquiring a connection", millis/float64(max(1, stat.AcquireCount())))
	})
	r.read("counter", func(add addSample) {
		stat := pool.Stat()
		add("agroal_acquire_count_total", "Successful connection acquisitions", float64(stat.AcquireCount()))
		add("agroal_creation_count_total", "Pool connections created", float64(stat.NewConnsCount()))
		add("agroal_reap_count_total", "Idle connections removed", float64(stat.MaxIdleDestroyCount()))
	})
}

// Write writes everything in the text format of Prometheus.
func (r *Registry) Write(w io.Writer) error {
	r.mu.Lock()
	sources := slices.Clone(r.sources)
	r.mu.Unlock()
	now := NewRegistry() // what the sources say, without holding the mutex while they work
	for _, source := range sources {
		source.read(func(name, help string, value float64, labels ...string) {
			s := now.at(source.kind, name, help, labels)
			s.value = value
		})
	}
	out := bufio.NewWriter(w)
	now.write(out)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.write(out)
	return out.Flush()
}

func (r *Registry) write(out *bufio.Writer) {
	number := func(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
	line := func(name, labels, value string) {
		if labels != "" {
			labels = "{" + labels + "}"
		}
		fmt.Fprintf(out, "%s%s %s\n", name, labels, value)
	}
	for _, name := range slices.Sorted(maps.Keys(r.families)) {
		f := r.families[name]
		if f.help != "" {
			fmt.Fprintf(out, "# HELP %s %s\n", name, f.help)
		}
		fmt.Fprintf(out, "# TYPE %s %s\n", name, f.kind)
		keys := slices.Sorted(maps.Keys(f.series))
		for _, labels := range keys {
			s := f.series[labels]
			if f.kind != "histogram" {
				line(name, labels, number(s.value))
				continue
			}
			before := labels
			if before != "" {
				before += ","
			}
			for i, most := range buckets {
				line(name+"_bucket", before+`le="`+number(most)+`"`, strconv.FormatUint(s.counts[i], 10))
			}
			line(name+"_bucket", before+`le="+Inf"`, strconv.FormatUint(s.count, 10))
			line(name+"_sum", labels, number(s.value))
			line(name+"_count", labels, strconv.FormatUint(s.count, 10))
		}
		if f.kind == "histogram" {
			fmt.Fprintf(out, "# TYPE %s_max gauge\n", name)
			for _, labels := range keys {
				line(name+"_max", labels, number(f.series[labels].max))
			}
		}
	}
}
