// Package memory gives memory back to the system when the server is idle.
//
// Go only collects garbage when the heap grows, or after two minutes, and then returns free memory slowly. A server at
// home answers a few large requests and then does nothing for hours, so it would keep the memory of its busiest moment.
package memory

import (
	"context"
	"os"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	interval = 5 * time.Second
	quiet    = 1 << 20 // bytes allocated in an interval; with less the server is idle
	worth    = 4 << 20 // bytes of growth that make a collection worth its time
)

// ReleaseWhenIdle looks regularly whether there is something to give back, until ctx ends. While the server is busy it
// does nothing, because the memory would be needed again at once.
func ReleaseWhenIdle(ctx context.Context) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	before, kept := read(), uint64(0)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		now := read()
		if now.allocated-before.allocated < quiet && now.held > kept+worth {
			debug.FreeOSMemory()
			now = read()
			kept = now.held
		}
		before = now
	}
}

type usage struct {
	allocated uint64 // since the start
	held      uint64 // taken from the system and not given back
}

func read() usage {
	samples := []metrics.Sample{
		{Name: "/gc/heap/allocs:bytes"}, {Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	metrics.Read(samples)
	return usage{samples[0].Value.Uint64(), samples[1].Value.Uint64() - samples[2].Value.Uint64()}
}

// Process returns how much memory the process has and how much of its addresses it uses, or 0 where nobody says it.
func Process() (resident, virtual int64) {
	return field(processStatus, "VmRSS"), field(processStatus, "VmSize")
}

var cpu struct {
	sync.Mutex
	busy, all uint64
}

// CPU returns which part of all processors was in use since the last call. It is only known on Linux.
func CPU() (usage float64, ok bool) {
	text, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, false
	}
	line, _, _ := strings.Cut(string(text), "\n") // cpu user nice system idle iowait ...
	var busy, all uint64
	for i, part := range strings.Fields(strings.TrimPrefix(line, "cpu")) {
		n, _ := strconv.ParseUint(part, 10, 64)
		if all += n; i != 3 && i != 4 {
			busy += n
		}
	}
	cpu.Lock()
	defer cpu.Unlock()
	if all > cpu.all {
		usage = float64(busy-cpu.busy) / float64(all-cpu.all)
	}
	cpu.busy, cpu.all = busy, all
	return usage, true
}
