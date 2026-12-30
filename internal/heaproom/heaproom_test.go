// SPDX-License-Identifier: MIT

package heaproom_test

import (
	"math"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"testing"

	"github.com/monstercameron/CashFlux/internal/heaproom"
)

// With what the app has in use, twice as much may be new before Go looks for garbage, so it looks half as
// often for the same work. How often it really looks depends on how busy the computer is, so the test asks
// Go when it will look next.
func TestThereIsRoomForTwiceAsMuch(t *testing.T) {
	t.Cleanup(func() { debug.SetMemoryLimit(math.MaxInt64) })
	t.Cleanup(func() { debug.SetGCPercent(100) })
	used := pieces(26 << 20)
	// room is how much may be new after a look.
	room := func() uint64 {
		read := []metrics.Sample{{Name: "/gc/heap/goal:bytes"}, {Name: "/gc/heap/live:bytes"}}
		runtime.GC()
		metrics.Read(read)
		return read[0].Value.Uint64() - read[1].Value.Uint64()
	}
	debug.SetGCPercent(100)
	usual := room()
	heaproom.Give()
	now := room()
	runtime.KeepAlive(used)
	if usual < 26<<20 || now < usual*19/10 {
		t.Errorf("%d bytes may be new, and %d without the package", now, usual)
	}
}

func pieces(size int) [][]byte {
	out := make([][]byte, size>>14)
	for i := range out {
		out[i] = make([]byte, 1<<14)
	}
	return out
}
