// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A payment counts in the month in which the money goes, on every page. The rent of March that is entered for April 2
// was held back in the budget of March, and one that was booked on Bills for that day came off nowhere on Home.
func TestAPaymentForNextMonthIsOfNextMonth(t *testing.T) {
	for name, pay := range map[string]func(*testing.T, *Host){
		"entered": func(t *testing.T, h *Host) {
			for _, day := range []time.Time{utcOn(2026, 3, 28), utcOn(2026, 4, 2)} { // its day was corrected
				edited(t, h.Kernel, func(tx *kernel.Tx) error {
					return kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "march", AccountID: "checking", CategoryID: "home", Date: day, Desc: "Rent", Payee: "Rent", Amount: money.New(-1200_00, "USD")})
				})
			}
		},
		"booked on Bills": func(t *testing.T, h *Host) {
			answered(h.Recurring.Pay(t.Context(), recurring.Payment{ID: "rent", Due: utcOn(2026, 3, 25), On: utcOn(2026, 4, 2)}))(t)
		},
	} {
		t.Run(name, func(t *testing.T) {
			now := utcOn(2026, 3, 27).Add(12 * time.Hour)
			h := rentHouse(t, &now, budgets.Simple)
			pay(t, h)
			if got := openRent(t, h, now); !slices.Equal(got, []string{"Apr 2 entered", "Apr 25 open"}) {
				t.Errorf("Bills asks for %v", got)
			}
			if line := budgetPage(t, h, utcOn(2026, 4, 1), utcOn(2026, 4, 30)).Budgets[0]; line.BillsDue.Amount != money.New(2400_00, "USD") {
				t.Errorf("the budget of April holds %v back", line.BillsDue.Amount)
			}
			home, err := h.Dashboard.Page(t.Context(), dashboard.View{})
			if err != nil {
				t.Fatal(err)
			}
			if after := home.Spendable.After; after == nil || after.Total.Amount != money.New(1200_00, "USD") {
				t.Errorf("Home does not name what comes right after March: %+v", after)
			}
			now = utcOn(2026, 4, 1).Add(12 * time.Hour) // the money is still there on the day before
			if got := openRent(t, h, now); !slices.Equal(got, []string{"Apr 2 entered", "Apr 25 open"}) {
				t.Errorf("in April Bills asks for %v", got)
			}
		})
	}
}

// Lessons begin on March 17, every week, and a company collects the money for music on the 5th. Budgets held money
// back for lessons on the 3rd and the 10th and for music that nobody has to pay any more, and Flex expected them.
func TestABudgetHoldsNothingBackThatNobodyAsksFor(t *testing.T) {
	now := utcOn(2026, 3, 12).Add(12 * time.Hour)
	h := rentHouse(t, &now, budgets.Flex)
	edited(t, h.Kernel, func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "lessons", Label: "Lessons", Amount: money.New(-50_00, "USD"), Cadence: domain.CadenceWeekly,
			NextDue: utcOn(2026, 3, 17), AccountID: "checking", CategoryID: "home", CreatedAt: now}); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "music", Label: "Music", Amount: money.New(-10_00, "USD"), Cadence: domain.CadenceMonthly, Autopay: true,
			NextDue: utcOn(2026, 3, 5), AccountID: "checking", CategoryID: "home", CreatedAt: utcOn(2026, 2, 1)})
	})
	page := budgetPage(t, h, utcOn(2026, 3, 1), utcOn(2026, 3, 31))
	if fixed := page.Pool.Fixed; len(fixed) != 1 || fixed[0].Expected != money.New(1360_00, "USD") {
		t.Errorf("Flex expects %+v, want the rent, three lessons and the music", fixed)
	}
	if _, err := h.Budgets.SetMethod(t.Context(), budgets.Simple); err != nil {
		t.Fatal(err)
	}
	if line := budgetPage(t, h, utcOn(2026, 3, 1), utcOn(2026, 3, 31)).Budgets[0]; line.BillsDue.Amount != money.New(1350_00, "USD") {
		t.Errorf("%v held back, want the rent and three lessons", line.BillsDue.Amount)
	}
}
