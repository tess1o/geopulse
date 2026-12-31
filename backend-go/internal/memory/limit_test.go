package memory

import (
	"math"
	"testing"
)

func TestTheLimitLeavesRoomInTheContainer(t *testing.T) {
	const mib = 1 << 20
	for _, c := range []struct{ current, container, want int64 }{
		{math.MaxInt64, 512 * mib, 512 * mib / 10 * 9},
		{300 * mib, 512 * mib, 300 * mib},  // GOMEMLIMIT is set
		{math.MaxInt64, -1, math.MaxInt64}, // there is no container, or it has no limit
		{math.MaxInt64, 0, math.MaxInt64},
	} {
		if got := limit(c.current, c.container); got != c.want {
			t.Errorf("%+v: got %d", c, got)
		}
	}
}
