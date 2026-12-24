// SPDX-License-Identifier: MIT

package networth

import "time"

// course counts how the points rose and fell. They are step months apart, or days when it is zero.
func course(points []Point, step int) Course {
	if len(points) < 2 {
		return Course{}
	}
	out := Course{Unit: Months, Parts: len(points) - 1}
	switch step {
	case 0:
		out.Unit = Day
	case 1:
		out.Unit = Month
	}
	turns := 0
	for i := 1; i < len(points); i++ {
		way := Up
		switch before, now := points[i-1].Net.Amount, points[i].Net.Amount; {
		case now == before:
			continue
		case now > before:
			out.Rises++
		default:
			out.Falls++
			way = Down
		}
		if out.Way != "" && out.Way != way {
			turns++
			out.Turn = points[i-1].Day
		}
		out.Way = way
	}
	if turns != 1 {
		out.Way, out.Turn = "", time.Time{}
	}
	return out
}
