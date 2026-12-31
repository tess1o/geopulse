package memory

import (
	"log/slog"
	"math"
	"path/filepath"
	"runtime/debug"
)

// RespectContainer tells the garbage collector how much memory the container has. Go does not look for that itself, and would
// let garbage grow until the system kills the process. GOMEMLIMIT, if it is set, counts instead.
func RespectContainer() {
	current := debug.SetMemoryLimit(-1)
	if wanted := limit(current, number(filepath.Join(cgroup, "memory.max"))); wanted != current {
		debug.SetMemoryLimit(wanted)
		slog.Info("memory limit from the container", "mib", wanted>>20)
	}
}

// limit leaves a tenth of the container for what the collector does not manage. A container without a limit has none, or -1.
func limit(current, container int64) int64 {
	if current != math.MaxInt64 || container <= 0 {
		return current
	}
	return container / 10 * 9
}
