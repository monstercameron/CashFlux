// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Commits tells the pages that the data changed. Add it to the observers of the kernel, or loaded
// data will not refresh.
type Commits struct{ version *rx.Signal[uint64] }

// NewCommits returns a Commits that has seen nothing yet.
func NewCommits() *Commits { return &Commits{version: rx.New(uint64(0))} }

// Committed implements kernel.Observer.
func (c *Commits) Committed(context.Context, kernel.Receipt) {
	c.version.Update(func(n uint64) uint64 { return n + 1 })
}

// Version changes with every commit.
func (c *Commits) Version() *rx.Signal[uint64] { return c.version }
