// SPDX-License-Identifier: MIT

package heaproom_test

import (
	"math"
	"runtime"
	"runtime/debug"
	"testing"

	"github.com/monstercameron/CashFlux/internal/heaproom"
)

// With what the app has in use, half as many looks for garbage are enough for the same work.
func TestThereAreHalfAsManyLooks(t *testing.T) {
	t.Cleanup(func() { debug.SetMemoryLimit(math.MaxInt64) })
	t.Cleanup(func() { debug.SetGCPercent(100) })
	used := pieces(26 << 20)
	looks := func() uint32 {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		for range 40 { // as many pages of 10 MB
			runtime.KeepAlive(pieces(10 << 20))
		}
		runtime.ReadMemStats(&after)
		return after.NumGC - before.NumGC
	}
	debug.SetGCPercent(100)
	usual := looks()
	heaproom.Give()
	now := looks()
	runtime.KeepAlive(used)
	if usual < 8 || now > usual*2/3 {
		t.Errorf("Go looks %d times, and %d times without the package", now, usual)
	}
}

func pieces(size int) [][]byte {
	out := make([][]byte, size>>14)
	for i := range out {
		out[i] = make([]byte, 1<<14)
	}
	return out
}
