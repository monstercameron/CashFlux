// SPDX-License-Identifier: MIT

package design

import (
	"slices"
	"testing"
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
