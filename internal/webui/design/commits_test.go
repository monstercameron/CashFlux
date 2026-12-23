// SPDX-License-Identifier: MIT

package design

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

func TestCommitsSkipsStartupHousekeepingReloads(t *testing.T) {
	c := NewCommits()
	ctx := t.Context()

	c.Committed(ctx, kernel.Receipt{Command: "dashboard.visit"})
	if got := c.Version().Peek(); got != 0 {
		t.Fatalf("dashboard.visit bumped version to %d, want 0", got)
	}

	c.Committed(ctx, kernel.Receipt{Command: "notifications.check"})
	if got := c.Version().Peek(); got != 0 {
		t.Fatalf("initial notifications.check bumped version to %d, want 0", got)
	}

	c.Committed(ctx, kernel.Receipt{Command: "notifications.check"})
	if got := c.Version().Peek(); got != 1 {
		t.Fatalf("subsequent notifications.check version = %d, want 1", got)
	}

	c.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
	if got := c.Version().Peek(); got != 2 {
		t.Fatalf("ordinary commit version = %d, want 2", got)
	}
}
