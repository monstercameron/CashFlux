// SPDX-License-Identifier: MIT

package design

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

func TestCommitsSkipsStartupHousekeepingReloads(t *testing.T) {
	c := NewCommits()
	ctx := t.Context()

	c.Committed(ctx, kernel.Receipt{Command: "dashboard.visit", Changes: []kernel.Change{{ID: "cashflux:visit:lastOpen"}}})
	if got := c.Version().Peek(); got != 0 {
		t.Fatalf("dashboard.visit bumped version to %d, want 0", got)
	}

	// Only routines runs notifications.check now, so pages must reload when it commits changes.
	c.Committed(ctx, kernel.Receipt{Command: "notifications.check"})
	if got := c.Version().Peek(); got != 1 {
		t.Fatalf("notifications.check bumped version to %d, want 1", got)
	}

	c.Committed(ctx, kernel.Receipt{Command: "notifications.check"})
	if got := c.Version().Peek(); got != 2 {
		t.Fatalf("subsequent notifications.check version = %d, want 2", got)
	}

	c.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
	if got := c.Version().Peek(); got != 3 {
		t.Fatalf("ordinary commit version = %d, want 3", got)
	}

	// A visit that takes over old tiles changes what Home shows.
	c.Committed(ctx, kernel.Receipt{Command: "dashboard.visit", Changes: []kernel.Change{{ID: "cashflux:visit:lastOpen"}, {ID: "us:kpi-assets"}}})
	if got := c.Version().Peek(); got != 4 {
		t.Fatalf("a visit that changed tiles left the version at %d, want 4", got)
	}
}
