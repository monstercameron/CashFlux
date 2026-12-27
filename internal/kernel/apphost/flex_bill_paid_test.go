// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The rent of $1,500.00 is due on the first of each month. In the Flex method its row is ticked off when the
// due date of that month is paid: on the day, early, or only marked.
func TestAFlexBillIsTickedOffForItsDueDate(t *testing.T) {
	april, may := utcOn(2026, 4, 1), utcOn(2026, 5, 1)
	pay := func(due, on time.Time) func(*testing.T, *Host) {
		return func(t *testing.T, h *Host) {
			if _, err := h.Recurring.Pay(t.Context(), recurring.Payment{ID: "rent", Due: due, On: on}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, c := range map[string]struct {
		do                  []func(*testing.T, *Host)
		march, april1, may1 bool
	}{
		"nothing is paid": {},
		"April, four days early": {
			do: []func(*testing.T, *Host){pay(utcOn(2026, 3, 1), utcOn(2026, 3, 1)), pay(april, utcOn(2026, 3, 28))}, march: true, april1: true,
		},
		"April and May in April": {
			do: []func(*testing.T, *Host){pay(utcOn(2026, 3, 1), utcOn(2026, 3, 1)), pay(april, april), pay(may, utcOn(2026, 4, 9))}, march: true, april1: true, may1: true,
		},
		"marked as paid": {
			do: []func(*testing.T, *Host){func(t *testing.T, h *Host) {
				if _, err := h.Recurring.MarkPaid(t.Context(), "recurring:rent", utcOn(2026, 3, 1)); err != nil {
					t.Fatal(err)
				}
				if _, err := h.Recurring.MarkPaid(t.Context(), "recurring:rent", april); err != nil {
					t.Fatal(err)
				}
			}}, march: true, april1: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			now := utcOn(2026, 4, 10).Add(12 * time.Hour)
			h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{{
				ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: "USD", OpeningBalance: money.New(10_000_00, "USD"),
			}}, nil, nil)
			if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return errors.Join(
					kernel.Put(tx, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed}),
					kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "rent", Label: "Rent", Amount: money.New(-1500_00, "USD"), Cadence: domain.CadenceMonthly,
						NextDue: utcOn(2026, 3, 1), AccountID: "chk", CategoryID: "home"}))
			}}); err != nil {
				t.Fatal(err)
			}
			if _, err := h.Budgets.SetMethod(t.Context(), budgets.Flex); err != nil {
				t.Fatal(err)
			}
			for _, step := range c.do {
				step(t, h)
			}
			for month, want := range map[time.Month]bool{time.March: c.march, time.April: c.april1, time.May: c.may1} {
				first := utcOn(2026, month, 1)
				page, err := h.Budgets.Page(t.Context(), budgets.View{From: first, To: first.AddDate(0, 1, -1)})
				if err != nil {
					t.Fatal(err)
				}
				if row := page.Pool.Fixed[0]; row.Done != want || row.Expected != money.New(1500_00, "USD") {
					t.Errorf("%s: %+v, want done: %v", month, row, want)
				}
			}
		})
	}
}
