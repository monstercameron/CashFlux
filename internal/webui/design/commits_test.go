// SPDX-License-Identifier: MIT

package design

import (
	"slices"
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

	// One that changed only alerts tells what shows alerts, and no page loads again for it.
	alerts := []kernel.Change{{Table: "appkv", ID: "cashflux:notify:feed"}, {Table: "appkv", ID: "cashflux:notify:delivered"}, {Table: "appkv", ID: "cashflux:notifhistory"}}
	c.Committed(ctx, kernel.Receipt{Command: "notifications.check", Changes: alerts})
	c.Committed(ctx, kernel.Receipt{Command: "notifications.visit", Changes: []kernel.Change{{Table: "appkv", ID: "cashflux:notify:lastSeen"}, {Table: "appkv", ID: "cashflux:wins-seen"}}})
	if version, got := c.Version().Peek(), c.Alerts().Peek(); version != 3 || got != 2 {
		t.Fatalf("after two commits of only alerts: version %d and alerts %d, want 3 and 2", version, got)
	}
	for name, receipt := range map[string]kernel.Receipt{
		"something else as well":       {Changes: append(slices.Clone(alerts), kernel.Change{Table: "tasks", ID: "t"})},
		"the rules for alerts":         {Changes: []kernel.Change{{Table: "appkv", ID: "cashflux:notify:ruleconfig"}}},
		"a record that has the name":   {Changes: []kernel.Change{{Table: "tasks", ID: "cashflux:notify:feed"}}},
		"another household altogether": {Changes: alerts, Whole: true},
	} {
		other := NewCommits()
		other.Committed(ctx, receipt)
		if other.Version().Peek() != 1 || other.Alerts().Peek() != 0 {
			t.Errorf("%s did not reach the pages", name)
		}
	}

	// A visit that takes over old tiles changes what Home shows.
	c.Committed(ctx, kernel.Receipt{Command: "dashboard.visit", Changes: []kernel.Change{{ID: "cashflux:visit:lastOpen"}, {ID: "us:kpi-assets"}}})
	if got := c.Version().Peek(); got != 4 {
		t.Fatalf("a visit that changed tiles left the version at %d, want 4", got)
	}
}
