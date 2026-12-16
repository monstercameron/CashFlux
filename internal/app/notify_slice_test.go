// SPDX-License-Identifier: MIT

package app

import (
	"testing"
	"time"
)

func TestRunStepsWithin(t *testing.T) {
	cases := []struct {
		name      string
		stepCost  time.Duration
		finishAt  int // the step that reports done; 0 = never
		budget    time.Duration
		wantDone  bool
		wantSteps int
	}{
		{"finishes inside the budget", time.Millisecond, 3, 5 * time.Millisecond, true, 3},
		{"stops when the budget is spent", time.Millisecond, 0, 5 * time.Millisecond, false, 5},
		{"slow step still runs once", 50 * time.Millisecond, 0, 5 * time.Millisecond, false, 1},
		{"slow step that finishes", 50 * time.Millisecond, 1, 5 * time.Millisecond, true, 1},
		{"free steps run until done", 0, 1000, 5 * time.Millisecond, true, 1000},
		{"finishing on the last affordable step", time.Millisecond, 5, 5 * time.Millisecond, true, 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clock := time.Unix(0, 0)
			now := func() time.Time { return clock }
			calls := 0
			step := func() bool {
				calls++
				clock = clock.Add(tc.stepCost)
				return calls == tc.finishAt
			}
			done, steps := runStepsWithin(tc.budget, now, step)
			if done != tc.wantDone || steps != tc.wantSteps || calls != steps {
				t.Fatalf("done=%v steps=%d calls=%d, want done=%v steps=%d", done, steps, calls, tc.wantDone, tc.wantSteps)
			}
		})
	}
}
