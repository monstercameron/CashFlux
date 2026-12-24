// SPDX-License-Identifier: MIT

package design

import "math"

// resampled returns what gives an outline another number of points, so that a way of 40 months can
// bend into one of 31. An outline with two sides goes along one and back along the other, and each
// keeps its ends.
func resampled(sides int) func(outline []float64, count int) []float64 {
	return func(outline []float64, count int) []float64 {
		have, want := len(outline)/2/sides, count/2/sides
		if have < 2 || want < 2 || have*2*sides != len(outline) || want*2*sides != count {
			return outline
		}
		out := make([]float64, 0, count)
		for side := range sides {
			points := outline[side*have*2 : (side+1)*have*2]
			for i := range want {
				at := float64(i) * float64(have-1) / float64(want-1)
				before := min(int(at), have-2)
				part := math.Min(at-float64(before), 1)
				for k := range 2 {
					from, to := points[2*before+k], points[2*before+2+k]
					out = append(out, from+(to-from)*part)
				}
			}
		}
		return out
	}
}
