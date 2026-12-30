// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestLastDayOpeningMentionsUnpaidBills(t *testing.T) {
	app, api := household(t)
	app.Fixture.Clock.Set(time.Date(2026, time.December, 31, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{
		ID: "dec-rent", Label: "Rent", Amount: usd(-120000), Cadence: domain.CadenceMonthly,
		NextDue:   time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC),
		AccountID: "checking", CategoryID: "home", CreatedAt: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC),
	})
	s := open(t, app, api, "/budgets?month=2026-12")
	s.WaitFor("budgets", has(s, "today, the last day"))
	// household(t) already seeds a $1,200 rent bill; adding $1,200 due today makes $2,400 in unpaid bills.
	if !strings.Contains(s.Text(), "Bills still to come need $2,400.") {
		t.Errorf("last-day opening omitted unpaid bill due today:\n%s", s.Text())
	}
}

func TestYearAllUnratedDoesNotClaimZero(t *testing.T) {
	app, api := household(t)
	for _, id := range []string{"food", "home"} {
		if _, err := app.Kernel.Do(t.Context(), kernel.Command{Name: "test.del", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			_, err := kernel.Delete(tx, kernel.Budgets, id)
			return err
		}}); err != nil {
			t.Fatal(err)
		}
	}
	kerneltest.Seed(t, app.Fixture, kernel.Budgets, domain.Budget{
		ID: "swiss", Name: "Swiss Unrated", CategoryID: "food", OwnerID: budgets.Shared,
		Period: domain.PeriodMonthly, Limit: money.New(80000, "CHF"),
	})
	s := open(t, app, api, "/budgets?view=year&year=2026")
	s.WaitFor("year table", has(s, "Swiss Unrated"))
	text := s.Text()
	if strings.Contains(text, "allow $0") {
		t.Errorf("Year view falsely claimed $0 when every budget lacked a rate:\n%s", text)
	}
	if !strings.Contains(text, "CHF") {
		t.Errorf("Year view did not name missing currency CHF:\n%s", text)
	}
	if len(s.QueryAll(`[role="row"][data-row-key="row-total"]`)) > 0 {
		t.Errorf("Year view rendered a $0 All budgets row when no budget has figures")
	}
}
