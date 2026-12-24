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
	version *rx.Signal[uint64]
}

// NewCommits returns a Commits that has seen nothing yet.
func NewCommits() *Commits { return &Commits{version: rx.New(uint64(0))} }

// Committed implements kernel.Observer.
func (c *Commits) Committed(_ context.Context, receipt kernel.Receipt) {
	if receipt.Command == "dashboard.visit" {
		// Home reads what changed since the last visit by itself. The first visit can do more, such as
		// taking over tiles of the old dashboard.
		if !slices.ContainsFunc(receipt.Changes, func(c kernel.Change) bool { return !strings.HasPrefix(c.ID, visitMoment) }) {
			return
		}
	}
	c.version.Update(func(n uint64) uint64 { return n + 1 })
}

// Version changes with every commit.
func (c *Commits) Version() *rx.Signal[uint64] { return c.version }
