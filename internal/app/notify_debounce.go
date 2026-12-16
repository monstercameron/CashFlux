// SPDX-License-Identifier: MIT

package app

import "time"

// notifyFirstDelay is how soon a catch-up starts when nothing else is pending:
// just long enough to leave the event that asked for it.
const notifyFirstDelay = 20 * time.Millisecond

// notifyQuietPeriod is how long the data must stay unchanged before a catch-up
// that a newer change superseded starts over. A sync, bank import or settings
// save writes in bursts; waiting for the burst to end restarts the job once
// instead of once per write. A variable so tests can shorten it.
var notifyQuietPeriod = 1500 * time.Millisecond

// notifyRunDelay picks how long to wait before starting a catch-up. A first
// request starts almost at once; one that replaces a run still waiting or
// working, or that saw the data change since it was scheduled, waits for quiet.
func notifyRunDelay(supersedes bool) time.Duration {
	if supersedes {
		return notifyQuietPeriod
	}
	return notifyFirstDelay
}

// notifyRuns tracks which catch-up run is current. epoch moves on every request,
// cancelling whatever was scheduled before; active is the epoch of the run that
// is waiting to start or still working, or 0 when none is in flight.
type notifyRuns struct {
	epoch  uint64
	active uint64
}

// begin records a new request and cancels the previous one. It returns the new
// run's epoch, whether the run may start (canStart false leaves nothing in
// flight), and whether it replaces a run that was still in flight and so should
// wait for quiet. A run cancelled from outside by moving epoch no longer counts
// as in flight.
func (r *notifyRuns) begin(canStart bool) (epoch uint64, supersedes bool) {
	supersedes = r.active != 0 && r.active == r.epoch
	r.epoch++
	r.active = 0
	if canStart {
		r.active = r.epoch
	}
	return r.epoch, supersedes && canStart
}

// end marks the run with this epoch finished; a newer run is left alone.
func (r *notifyRuns) end(epoch uint64) {
	if r.active == epoch {
		r.active = 0
	}
}
