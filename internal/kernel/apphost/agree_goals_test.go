// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// Home's Goals tile and the Goals page must show the same amount and percentage for every money
// goal, including money set aside in accounts (#867).
func TestHomeAndGoalsAgreeOnSetAsideMoney(t *testing.T) {
	t.Parallel()
	allGoalsTile := dashboard.View{
		Tiles: map[string]widgetcfg.Config{
			dashboard.TileGoals: dashboard.Options{Rows: 20}.Settings(),
		},
	}

	assertAgree := func(t *testing.T, host *Host) {
		t.Helper()
		home, err := host.Dashboard.Page(t.Context(), allGoalsTile)
		if err != nil {
			t.Fatal(err)
		}
		page, err := host.Goals.Page(t.Context(), goals.View{})
		if err != nil {
			t.Fatal(err)
		}
		byID := map[string]goals.Row{}
		for _, group := range page.Groups {
			for _, row := range group.Rows {
				byID[row.ID] = row
			}
		}
		if len(home.Tiles.Goals.Rows) == 0 {
			t.Fatal("Home Goals tile has no rows")
		}
		for _, h := range home.Tiles.Goals.Rows {
			g, ok := byID[h.ID]
			if !ok {
				t.Errorf("goal %s on Home is missing from Goals page", h.ID)
				continue
			}
			if !h.Financial || g.Have == nil {
				continue
			}
			if h.Saved != *g.Have {
				t.Errorf("goal %s (%s): Home Saved=%v, Goals Have=%v", h.ID, h.Name, h.Saved, *g.Have)
			}
			if h.Percent != g.Percent {
				t.Errorf("goal %s (%s): Home Percent=%d%%, Goals Percent=%d%%", h.ID, h.Name, h.Percent, g.Percent)
			}
		}
	}

	t.Run("sample household", func(t *testing.T) {
		_, host := emptyHost(t)
		if _, err := host.Setup.LoadSample(t.Context()); err != nil {
			t.Fatal(err)
		}
		assertAgree(t, host)
	})

	t.Run("money set aside in account", func(t *testing.T) {
		_, host := emptyHost(t)
		if _, err := host.Accounts.Add(t.Context(), accounts.Draft{
			ID: "acct-savings",
			Details: accountedit.Details{
				Name:     "Savings",
				Type:     domain.TypeSavings,
				Currency: "USD",
				OwnerID:  domain.GroupOwnerID,
				Opening:  money.New(5000_00, "USD"),
			},
		}); err != nil {
			t.Fatal(err)
		}
		target := money.New(2000_00, "USD")
		if _, err := host.Goals.Add(t.Context(), goals.Draft{
			ID:        "goal-trip",
			Name:      "Summer trip",
			Measure:   goals.Money,
			Currency:  "USD",
			Target:    &target,
			AccountID: "acct-savings",
			OwnerID:   domain.GroupOwnerID,
		}); err != nil {
			t.Fatal(err)
		}
		aside := money.New(800_00, "USD")
		if _, err := host.Goals.SetAside(t.Context(), goals.SetAside{
			ID:        "aside-1",
			GoalID:    "goal-trip",
			AccountID: "acct-savings",
			Amount:    &aside,
		}); err != nil {
			t.Fatal(err)
		}

		assertAgree(t, host)

		home, err := host.Dashboard.Page(t.Context(), allGoalsTile)
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(home.Tiles.Goals.Rows, func(g dashboard.GoalRow) bool { return g.ID == "goal-trip" })
		if at < 0 {
			t.Fatalf("goal-trip missing from Home Goals tile: %+v", home.Tiles.Goals.Rows)
		}
		got := home.Tiles.Goals.Rows[at]
		if got.Saved != aside || got.Percent != 40 {
			t.Errorf("goal-trip on Home = %v (%d%%), want %v (40%%)", got.Saved, got.Percent, aside)
		}
	})
}
