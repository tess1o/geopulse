package memory

import (
	"bufio"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"strings"
)

// Usage is the memory of the backend at one moment, in bytes. A value the system does not tell is -1: the process is
// only known on Linux, and the container only with cgroups v2.
type Usage struct {
	Heap      int64 `json:"heapUsedBytes"`
	Process   int64 `json:"processBytes"`
	Container int64 `json:"containerBytes"`
}

// Limits are what the backend may use at most, and the highest use since it was started. Bytes; -1 when unknown.
type Limits struct {
	Heap          int64
	Container     int64
	ProcessPeak   int64
	ContainerPeak int64
}

const (
	processStatus = "/proc/self/status"
	cgroup        = "/sys/fs/cgroup"
)

// Now measures the use of memory. It needs no lock and well under a millisecond.
func Now() Usage {
	samples := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(samples)
	return Usage{int64(samples[0].Value.Uint64()), field(processStatus, "VmRSS"), number(filepath.Join(cgroup, "memory.current"))}
}

// Max returns the larger one of each value.
func (u Usage) Max(other Usage) Usage {
	return Usage{max(u.Heap, other.Heap), max(u.Process, other.Process), max(u.Container, other.Container)}
}

// ReadLimits returns the limits and peaks.
func ReadLimits() Limits {
	l := Limits{Container: number(filepath.Join(cgroup, "memory.max")), ProcessPeak: field(processStatus, "VmHWM"),
		ContainerPeak: number(filepath.Join(cgroup, "memory.peak"))}
	// Without GOMEMLIMIT the heap may take everything there is.
	switch l.Heap = debug.SetMemoryLimit(-1); {
	case l.Heap != math.MaxInt64:
	case l.Container > 0:
		l.Heap = l.Container
	default:
		l.Heap = field("/proc/meminfo", "MemTotal")
	}
	return l
}

// Details is what the log shows about memory when somebody looks for a problem with it.
func Details() map[string]int64 {
	u, l := Now(), ReadLimits()
	stat := filepath.Join(cgroup, "memory.stat")
	return map[string]int64{"heapUsedBytes": u.Heap, "heapMaxBytes": l.Heap,
		"rssBytes": u.Process, "rssPeakBytes": l.ProcessPeak, "rssAnonBytes": field(processStatus, "RssAnon"), "rssFileBytes": field(processStatus, "RssFile"),
		"cgroupCurrentBytes": u.Container, "cgroupPeakBytes": l.ContainerPeak, "cgroupLimitBytes": l.Container,
		"cgroupAnonBytes": field(stat, "anon"), "cgroupFileBytes": field(stat, "file"), "cgroupKernelBytes": field(stat, "kernel")}
}

// field reads a line like "VmRSS:  123 kB" or "anon 123".
func field(path, name string) int64 {
	file, err := os.Open(path)
	if err != nil {
		return -1
	}
	defer file.Close()
	for lines := bufio.NewScanner(file); lines.Scan(); {
		words := strings.Fields(lines.Text())
		if len(words) < 2 || strings.TrimSuffix(words[0], ":") != name {
			continue
		}
		n, err := strconv.ParseInt(words[1], 10, 64)
		if err != nil {
			return -1
		}
		if len(words) > 2 && words[2] == "kB" {
			n *= 1024
		}
		return n
	}
	return -1
}

// number reads a file with one number. A limit that is not set is the word max.
func number(path string) int64 {
	text, err := os.ReadFile(path)
	if err != nil {
		return -1
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(text)), 10, 64)
	if err != nil {
		return -1
	}
	return n
}
