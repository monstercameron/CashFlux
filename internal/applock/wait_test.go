// SPDX-License-Identifier: MIT

package applock

import (
	"math"
	"testing"
	"time"
)

func TestWait(t *testing.T) {
	last := time.Date(2026, 3, 18, 9, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		wrong       int
		since, want time.Duration
	}{
		{0, 0, 0}, {4, 0, 0},
		{5, 0, time.Minute}, {5, 59 * time.Second, time.Second}, {5, time.Minute, 0}, {5, time.Hour, 0},
		{6, 0, 2 * time.Minute}, {10, 0, 32 * time.Minute}, {11, 0, time.Hour}, {12, 0, time.Hour}, {math.MaxInt, 0, time.Hour},
		{12, -time.Second, 0}, // The clock was set back.
	} {
		if got := Wait(test.wrong, last, last.Add(test.since)); got != test.want {
			t.Errorf("%d wrong, %v later: %v, want %v", test.wrong, test.since, got, test.want)
		}
	}
}
