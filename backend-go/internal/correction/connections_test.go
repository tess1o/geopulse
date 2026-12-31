package correction_test

import (
	"sync"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// Each preview keeps a connection until it is done. When it waits for a second one meanwhile, a few of them stop everybody.
func TestManyPreviewsAtOnceLeaveConnectionsForEachOther(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_DB_POOL_ACQUISITION_TIMEOUT": "5s"})
	f := &fixture{b, t, b.User("anna")}
	f.recordCommute()
	all := previews(f, 30, edit("SET_LABEL", "08:46", "12:01", M{"visitName": "Desk"}))
	for status, n := range all() {
		if status != 200 {
			t.Errorf("%d of 30 previews were answered with %d", n, status)
		}
	}
}

// The provider of addresses may need seconds. Previews that wait for it must not take all connections.
func TestPreviewsThatWaitForAnAddressDoNotStopOthers(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_DB_POOL_ACQUISITION_TIMEOUT": "3s"})
	f := &fixture{b, t, b.User("anna")}
	f.recordCommute()
	calls, release := b.Geocoder.Calls(), b.Geocoder.Hold()
	defer release()
	all := previews(f, 12, M{"op": "FILL", "activities": []M{{"segmentType": "STAY", "startTime": clock("20:00"), "endTime": clock("21:00"), "latitude": 49.9, "longitude": 24.2}}})
	b.Eventually("a preview asks for the address", func() bool { return b.Geocoder.Calls() > calls })
	for range 5 {
		f.u.Get(path).Want(200)
	}
	release()
	for status, n := range all() {
		if status != 200 {
			t.Errorf("%d of 12 previews were answered with %d", n, status)
		}
	}
}

// previews starts as many at once. The result waits for them and counts their status.
func previews(f *fixture, n int, body M) func() map[int]int {
	var mu sync.Mutex
	var wg sync.WaitGroup
	counts := map[int]int{}
	for range n {
		wg.Go(func() {
			status := f.u.Post(path+"/preview", body).Status
			mu.Lock()
			defer mu.Unlock()
			counts[status]++
		})
	}
	return func() map[int]int { wg.Wait(); return counts }
}
