// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"slices"
	"testing"
)

// Green, amber and violet say something else: right or wrong, take care, and what can be pressed.
func TestNoAreaTakesAnInkThatMeansSomething(t *testing.T) {
	seen := map[string]Area{}
	for _, a := range areaInks {
		if slices.Contains([]string{"--fw-chart-1", "--fw-chart-2", "--fw-chart-3"}, a.ink) {
			t.Errorf("%s has %s, which means something already", a.area, a.ink)
		}
		if other, taken := seen[a.ink]; taken {
			t.Errorf("%s and %s have the same ink", a.area, other)
		}
		seen[a.ink] = a.area
	}
	for path, s := range signs {
		if !slices.ContainsFunc(areaInks, func(a struct {
			area Area
			ink  string
		}) bool {
			return a.area == s.area
		}) {
			t.Errorf("%s stands in the area %q, which has no ink", path, s.area)
		}
		if (s.glyph == nil) == (s.picture == nil) {
			t.Errorf("%s needs one picture, a glyph or a drawing", path)
		}
	}
}

// Every sign has a movement of its own: one name for each drawing, and a part that moves.
func TestEverySignMovesInItsOwnWay(t *testing.T) {
	drawings := map[string]*picture{}
	look := func(where string, s sign) {
		p := s.picture
		if p == nil {
			return // the glyphs of Widgets have theirs
		}
		if other := drawings[p.name]; other != nil && other != p {
			t.Errorf("%s: two drawings are named %q, so one takes the movement of the other", where, p.name)
		}
		drawings[p.name] = p
		if len(p.rules()) == 0 {
			t.Errorf("the sign of %s stands still", where)
		}
	}
	for path, s := range signs {
		look(path, s)
	}
	for _, a := range areaInks {
		s, ok := areaSigns[a.area]
		if !ok {
			t.Errorf("the area %s has no sign", a.area)
		}
		look(string(a.area), s)
	}
}
