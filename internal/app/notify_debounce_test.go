// SPDX-License-Identifier: MIT

package app

import (
	"testing"
	"time"
)

func TestNotifyRunDelay(t *testing.T) {
	old := notifyQuietPeriod
	t.Cleanup(func() { notifyQuietPeriod = old })
	cases := []struct {
		name       string
		supersedes bool
		quiet      time.Duration
		want       time.Duration
	}{
		{"first request starts promptly", false, 1500 * time.Millisecond, notifyFirstDelay},
		{"replacing a run waits for quiet", true, 1500 * time.Millisecond, 1500 * time.Millisecond},
		{"quiet period is adjustable", true, 100 * time.Millisecond, 100 * time.Millisecond},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			notifyQuietPeriod = tc.quiet
			if got := notifyRunDelay(tc.supersedes); got != tc.want {
				t.Fatalf("notifyRunDelay(%v) = %s, want %s", tc.supersedes, got, tc.want)
			}
		})
	}
	if notifyFirstDelay >= old {
		t.Fatalf("first delay %s should be shorter than the quiet period %s", notifyFirstDelay, old)
	}
}

func TestNotifyRunsDebounceBookkeeping(t *testing.T) {
	type action struct {
		kind     string // "begin", "end-last", "cancel" (external epoch++), "end-stale"
		canStart bool
		want     bool // for begin: supersedes
	}
	cases := []struct {
		name    string
		actions []action
	}{
		{"idle request starts promptly", []action{{kind: "begin", canStart: true, want: false}}},
		{"request with a run in flight waits for quiet", []action{
			{kind: "begin", canStart: true, want: false},
			{kind: "begin", canStart: true, want: true},
			{kind: "begin", canStart: true, want: true},
		}},
		{"after the run ends the next request is prompt", []action{
			{kind: "begin", canStart: true},
			{kind: "end-last"},
			{kind: "begin", canStart: true, want: false},
		}},
		{"after an outside cancel the next request is prompt", []action{
			{kind: "begin", canStart: true},
			{kind: "cancel"},
			{kind: "begin", canStart: true, want: false},
		}},
		{"a paused request starts nothing and the next is prompt", []action{
			{kind: "begin", canStart: true},
			{kind: "begin", canStart: false, want: false},
			{kind: "begin", canStart: true, want: false},
		}},
		{"a superseded run ending does not clear the newer one", []action{
			{kind: "begin", canStart: true},
			{kind: "begin", canStart: true, want: true},
			{kind: "end-stale"},
			{kind: "begin", canStart: true, want: true},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var runs notifyRuns
			var epochs []uint64
			for i, a := range tc.actions {
				switch a.kind {
				case "begin":
					epoch, supersedes := runs.begin(a.canStart)
					if epoch != runs.epoch {
						t.Fatalf("step %d: begin returned epoch %d, current is %d", i, epoch, runs.epoch)
					}
					if supersedes != a.want {
						t.Fatalf("step %d: supersedes = %v, want %v", i, supersedes, a.want)
					}
					if (runs.active == epoch) != a.canStart {
						t.Fatalf("step %d: active = %d after begin(%v) of epoch %d", i, runs.active, a.canStart, epoch)
					}
					epochs = append(epochs, epoch)
				case "end-last":
					runs.end(epochs[len(epochs)-1])
				case "end-stale":
					runs.end(epochs[len(epochs)-2])
				case "cancel":
					runs.epoch++
				}
			}
		})
	}
}
