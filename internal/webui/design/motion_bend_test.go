// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"slices"
	"testing"
)

func TestAnOutlineBendsIntoOneWithOtherPoints(t *testing.T) {
	line := []float64{0, 0, 0.5, 1, 1, 0}
	if got := resampled(1)(line, 10); !slices.Equal(got, []float64{0, 0, 0.25, 0.5, 0.5, 1, 0.75, 0.5, 1, 0}) {
		t.Errorf("one side: %v", got)
	}
	// Along the upper edge and back along the lower one: the corners stay where they are.
	area := []float64{0, 0.2, 0.5, 0.4, 1, 0.6, 1, 1, 0.5, 1, 0, 1}
	if got := resampled(2)(area, 8); !slices.Equal(got, []float64{0, 0.2, 1, 0.6, 1, 1, 0, 1}) {
		t.Errorf("two sides: %v", got)
	}
	if got := resampled(1)(line, 2); !slices.Equal(got, line) {
		t.Errorf("a single point is no way to bend into: %v", got)
	}
}
