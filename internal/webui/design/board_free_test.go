// SPDX-License-Identifier: MIT

package design

import (
	"slices"
	"testing"
)

func TestTilesFillWhatIsFreeBelowThem(t *testing.T) {
	tile := func(id string, size TileSize) Placed { return Placed{ID: id, Size: size} }
	for _, c := range []struct {
		name    string
		tiles   []Placed
		heights map[string]int
		want    []int
	}{
		{"beside a tall one at the end", []Placed{tile("short", TileHalf), tile("tall", TileHalf)}, map[string]int{"short": 90, "tall": 420}, []int{330, 0}},
		{"above a wider one that starts below the tall one",
			[]Placed{tile("a", TileSmall), tile("b", TileSmall), tile("c", TileHalf), tile("d", TileHalf), tile("e", TileHalf)},
			map[string]int{"a": 100, "b": 300, "c": 200, "d": 50, "e": 150}, []int{200, 0, 0, 0, 0}},
		{"short ones stack", []Placed{tile("tall", TileHalf), tile("a", TileHalf), tile("b", TileHalf), tile("c", TileHalf)},
			map[string]int{"tall": 300, "a": 100, "b": 40, "c": 100}, []int{0, 0, 0, 140}},
		{"a height is missing", []Placed{tile("short", TileHalf), tile("tall", TileHalf)}, map[string]int{"short": 90}, []int{0, 0}},
		{"no tiles", nil, nil, []int{}},
	} {
		if got := freeBelow(c.tiles, c.heights, 4); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
