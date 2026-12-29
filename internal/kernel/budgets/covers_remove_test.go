// SPDX-License-Identifier: MIT

package budgets_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestReverseCoversAcrossRhythms(t *testing.T) {
	cases := []struct {
		fromPeriod, toPeriod budgets.Period
		day                  int
		remove               string
	}{
		{budgets.Monthly, budgets.Quarterly, 10, "fun"},
		{budgets.Quarterly, budgets.Monthly, 10, "food"},
		{budgets.Monthly, budgets.Yearly, 10, "fun"},
		{budgets.Yearly, budgets.Monthly, 10, "food"},
		{budgets.Monthly, budgets.Weekly, 2, "fun"},
		{budgets.Weekly, budgets.Monthly, 2, "food"},
	}
	for _, tc := range cases {
		name := fmt.Sprintf("%s->%s_day%d_remove_%s", tc.fromPeriod, tc.toPeriod, tc.day, tc.remove)
		t.Run(name, func(t *testing.T) {
			now := time.Date(2026, 12, tc.day, 12, 0, 0, 0, time.UTC)
			_, api, rates := seedCarryHouse(t, now, budgets.ZeroBased, true, false, 0, "USD", budgets.Monthly)
			for _, id := range []string{"food", "fun", "trip"} {
				fm, err := api.Form(t.Context(), id, now)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := api.RemoveWithHistory(t.Context(), id, fm.Stamp); err != nil {
					t.Fatal(err)
				}
			}
			start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
			if tc.fromPeriod == budgets.Yearly || tc.toPeriod == budgets.Yearly {
				start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			}
			if _, err := api.Add(t.Context(), budgets.Draft{ID: "food", CategoryIDs: []string{"food"}, OwnerID: budgets.Shared, Period: tc.toPeriod, Amount: usd(300_00), Day: start}); err != nil {
				t.Fatal(err)
			}
			if _, err := api.Add(t.Context(), budgets.Draft{ID: "fun", CategoryIDs: []string{"fun"}, OwnerID: budgets.Shared, Period: tc.fromPeriod, Amount: usd(300_00), Day: start}); err != nil {
				t.Fatal(err)
			}
			before := page(t, api, carryMonthView(2026, 12, ""))
			wantAll := allJobsBase(t, before, rates)
			fmFood, err := api.Form(t.Context(), "food", now)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := api.Cover(t.Context(), budgets.Cover{
				Day:   now,
				Moves: []budgets.Move{{ToID: "food", Stamp: fmFood.Stamp, From: map[string]money.Money{"fun": usd(50_00)}}},
			}); err != nil {
				t.Fatal(err)
			}
			fmGone, err := api.Form(t.Context(), tc.remove, now)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := api.Remove(t.Context(), tc.remove, fmGone.Stamp); err != nil {
				t.Fatal(err)
			}
			after := page(t, api, carryMonthView(2026, 12, ""))
			if gotAll := allJobsBase(t, after, rates); gotAll != wantAll {
				t.Errorf("December ALL = %v, want %v (Raised on remaining changed?)", gotAll, wantAll)
			}
			for _, l := range after.Budgets {
				if !l.Raised.IsZero() {
					t.Errorf("remaining budget %s still has Raised = %v, want 0", l.ID, l.Raised)
				}
			}
		})
	}
}
