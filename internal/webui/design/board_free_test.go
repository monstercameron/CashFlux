// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// A tile closes a small step below it. It does not become a tall one that is half empty.
func TestTilesFillWhatIsFreeBelowThem(t *testing.T) {
	tile := func(id string, size TileSize) Placed { return Placed{ID: id, Size: size} }
	for _, c := range []struct {
		name    string
		tiles   []Placed
		heights map[string]int
		want    []int
	}{
		{"a little lower than its neighbour", []Placed{tile("short", TileHalf), tile("tall", TileHalf)}, map[string]int{"short": 400, "tall": 500}, []int{100, 0}},
		{"much lower than its neighbour", []Placed{tile("short", TileHalf), tile("tall", TileHalf)}, map[string]int{"short": 90, "tall": 420}, []int{0, 0}},
		{"just too low", []Placed{tile("short", TileHalf), tile("tall", TileHalf)}, map[string]int{"short": 400, "tall": 601}, []int{0, 0}},
		{"above a wider one that starts below the tall one",
			[]Placed{tile("a", TileSmall), tile("b", TileSmall), tile("c", TileHalf), tile("d", TileHalf), tile("e", TileHalf)},
			map[string]int{"a": 250, "b": 300, "c": 200, "d": 50, "e": 100}, []int{50, 0, 0, 0, 50}},
		{"short ones stack", []Placed{tile("tall", TileHalf), tile("a", TileHalf), tile("b", TileHalf), tile("c", TileHalf)},
			map[string]int{"tall": 300, "a": 100, "b": 40, "c": 200}, []int{0, 0, 0, 40}},
		{"a height is missing", []Placed{tile("short", TileHalf), tile("tall", TileHalf)}, map[string]int{"short": 90}, []int{0, 0}},
		{"no tiles", nil, nil, []int{}},
	} {
		if got := fillBelow(c.tiles, c.heights, 4); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestHeightBatchCoalescesAndCancels(t *testing.T) {
	heights := rx.NewEqual(map[string]int{}, maps.Equal[map[string]int])
	updates := 0
	base, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx, owner := rx.NewRootContext(base)
	defer owner.Dispose()
	rx.WatchSync(ctx, func(tr *rx.Track) {
		if len(heights.Get(tr)) > 0 {
			updates++
		}
	})
	batch := newHeightBatch(ctx, heights)
	batch.set("a", 100)
	batch.set("b", 200)
	batch.set("a", 150)
	batch.flush()
	if updates != 1 {
		t.Fatalf("updates = %d, want 1", updates)
	}
	got := heights.Peek()
	if got["a"] != 150 || got["b"] != 200 {
		t.Fatalf("heights = %v, want a=150 b=200", got)
	}
	batch.set("a", 150)
	batch.flush()
	if updates != 1 {
		t.Fatalf("no-op set triggered extra update: updates = %d", updates)
	}
	batch.set("c", 300)
	cancel()
	time.Sleep(30 * time.Millisecond)
	if _, exists := heights.Peek()["c"]; exists {
		t.Fatalf("cancelled heightBatch flushed c: %v", heights.Peek())
	}
}
