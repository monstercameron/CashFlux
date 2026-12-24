// SPDX-License-Identifier: MIT

package goals_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/goals"
)

type gatedTrial struct {
	goals.API
	release chan struct{}
	called  chan struct{}
}

func (g gatedTrial) Trial(ctx context.Context, id string) (goals.Trial, error) {
	select {
	case <-g.called:
	default:
		close(g.called)
	}
	<-g.release
	return g.API.Trial(ctx, id)
}

func TestQuickDragBeforeTrialArrivesKeepsTargetStop(t *testing.T) {
	gate := gatedTrial{release: make(chan struct{}), called: make(chan struct{})}
	s := open(t, "/goals", func(f *fake) {
		gate.API = share{f.API, day(2027, 6, 1)}
		f.API = gate
	})
	// Immediately shows present value without waiting for Trial.
	s.sees("With $100 a month, Boat is reached in August 2027.")
	// Drag all the way right (100 out of 100 = ~$200/mo) before Trial responds.
	s.Find("slider", "Amount a month").Input("100")
	// Release Trial now; the slider must settle on $200 a month, not snap back to $100.
	close(gate.release)
	s.wayNamed("boat", "Apr 2027")
	s.sees("With $200 a month, Boat is reached in April 2027, 4 months sooner.")
}

func TestDeferredTrialDoesNotBlockInitialOpen(t *testing.T) {
	gate := gatedTrial{release: make(chan struct{}), called: make(chan struct{})}
	s := open(t, "/goals", func(f *fake) {
		gate.API = share{f.API, day(2027, 6, 1)}
		f.API = gate
	})
	s.sees("Boat")
	s.sees("With $100 a month, Boat is reached in August 2027.")
	select {
	case <-gate.called:
	case <-time.After(2 * time.Second):
		t.Fatal("Trial was not requested after mount")
	}
	close(gate.release)
	s.wayNamed("boat", "Aug 2027")
}
