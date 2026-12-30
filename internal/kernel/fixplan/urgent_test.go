// SPDX-License-Identifier: MIT

package fixplan_test

import (
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// An account below zero and what was due before today cannot wait for a step. The order of the steps stays.
func TestWhatCannotWait(t *testing.T) {
	overdrawn := holds("checking", domain.TypeChecking, usd(-120_00))
	h := household(t, "USD", []domain.Account{overdrawn, holds("savings", domain.TypeSavings, usd(900_00))})
	kerneltest.Seed(t, h.Fixture, kernel.Recurring,
		domain.Recurring{ID: "gym", Label: "Gym", AccountID: "checking", Amount: usd(-45_00), Cadence: domain.CadenceMonthly, NextDue: h.Today().AddDate(0, 0, -8)},
		domain.Recurring{ID: "rent", Label: "Rent", AccountID: "checking", Amount: usd(-700_00), Cadence: domain.CadenceMonthly, NextDue: h.Today().AddDate(0, 0, 5)})
	page := h.page(t)
	if len(page.Overdrawn) != 1 || page.Overdrawn[0].AccountID != "checking" || page.Overdrawn[0].Name != "The checking" || page.Overdrawn[0].By != usd(120_00) {
		t.Errorf("overdrawn: %+v", page.Overdrawn)
	}
	if len(page.Late) != 1 || page.Late[0].BillID != "recurring:gym" || page.Late[0].Amount != usd(45_00) || !page.Late[0].Day.Equal(h.Today().AddDate(0, 0, -8)) {
		t.Errorf("late: %+v", page.Late)
	}
	if page.LateTotal.Amount != usd(45_00) || len(page.LateTotal.Missing) != 0 {
		t.Errorf("late together: %+v", page.LateTotal)
	}

	kerneltest.Seed(t, h.Fixture, kernel.Recurring, domain.Recurring{ID: "fee", Label: "Fee", AccountID: "checking", Amount: money.New(-500, "JPY"), Cadence: domain.CadenceMonthly, NextDue: h.Today().AddDate(0, 0, -9)})
	if page = h.page(t); len(page.Late) != 2 || len(page.LateTotal.Missing) != 1 {
		t.Errorf("a late bill without an exchange rate is not named as missing: %+v, %+v", page.Late, page.LateTotal)
	}
}

// A sum that does not fit is an error and not a wrong amount.
func TestLateBillsWhoseSumDoesNotFit(t *testing.T) {
	h := household(t, "USD", []domain.Account{holds("checking", domain.TypeChecking, usd(900_00))})
	for _, id := range []string{"gym", "rent"} {
		kerneltest.Seed(t, h.Fixture, kernel.Recurring, domain.Recurring{ID: id, Label: id, AccountID: "checking", Amount: usd(-math.MaxInt64 / 4 * 3), Cadence: domain.CadenceMonthly, NextDue: h.Today().AddDate(0, 0, -8)})
	}
	if page, err := h.Page(t.Context()); err == nil {
		t.Errorf("says %+v", page.LateTotal)
	}
}
