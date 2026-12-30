// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// visitMoment begins the ids of the values that say when Home was visited.
const visitMoment = "cashflux:visit:"

// Commits tells the pages that the data changed. Add it to the observers of the kernel, or loaded
// data will not refresh.
type Commits struct {
	version, alerts, days *rx.Signal[uint64]
}

// alertValues are the named values that hold only alerts and what somebody did with them. The app looks for
// alerts a moment after every save, so a page that shows none must not load again for them.
var alertValues = map[string]bool{
	"cashflux:notify:feed": true, "cashflux:notify:delivered": true, "cashflux:notify:lastSeen": true,
	"cashflux:notify:answers": true, "cashflux:notifhistory": true, "cashflux:wins-seen": true,
}

// onlyAlerts reports whether a command changed alerts and nothing else.
func onlyAlerts(changes []kernel.Change) bool {
	return len(changes) > 0 && !slices.ContainsFunc(changes, func(c kernel.Change) bool {
		return c.Table != kernel.Values.Table() || !alertValues[c.ID]
	})
}

// NewCommits returns a Commits that has seen nothing yet.
func NewCommits() *Commits {
	return &Commits{version: rx.New(uint64(0)), alerts: rx.New(uint64(0)), days: rx.New(uint64(0))}
}

// Committed implements kernel.Observer.
func (c *Commits) Committed(_ context.Context, receipt kernel.Receipt) {
	if receipt.Command == "dashboard.visit" {
		// Home reads what changed since the last visit by itself. The first visit can do more, such as
		// taking over tiles of the old dashboard.
		if !slices.ContainsFunc(receipt.Changes, func(c kernel.Change) bool { return !strings.HasPrefix(c.ID, visitMoment) }) {
			return
		}
	}
	if !receipt.Whole && onlyAlerts(receipt.Changes) {
		c.alerts.Update(func(n uint64) uint64 { return n + 1 })
		return
	}
	c.version.Update(func(n uint64) uint64 { return n + 1 })
}

// NewDay tells the pages that a new day may have begun. Everything that is open is then worked out again
// once, and nothing is when it is still the same day. Whoever watches the clock calls it.
func (c *Commits) NewDay() { c.days.Update(func(n uint64) uint64 { return n + 1 }) }

// Days changes with every call of NewDay.
func (c *Commits) Days() *rx.Signal[uint64] { return c.days }

// Version changes with every commit that a page can show something of, except those of Alerts.
func (c *Commits) Version() *rx.Signal[uint64] { return c.version }

// Alerts changes with every commit that changed only alerts. What shows alerts follows both.
func (c *Commits) Alerts() *rx.Signal[uint64] { return c.alerts }
