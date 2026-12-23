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
		if (s.glyph == nil) == (s.path == "") {
			t.Errorf("%s needs one picture, a glyph or a path", path)
		}
	}
}
