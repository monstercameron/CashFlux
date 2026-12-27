// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A payment of $200.00 for a car bill of $700.00 leaves $500.00 to pay, and that is not free. Paid in two
// parts the bill takes as much out of its budget as paid at once.
func TestABillPaidInPartsStaysInItsBudget(t *testing.T) {
	now := utcOn(2026, 3, 10).Add(12 * time.Hour)
	h := carHousehold(t, &now, 620_00, 15, 700_00)
	form, err := h.Recurring.Form(t.Context(), "bill")
	if err != nil {
		t.Fatal(err)
	}
	form.PaysAccountID = "car"
	if _, err := h.Recurring.Edit(t.Context(), form); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{
		ID: "part1", FromAccountID: "checking", ToAccountID: "car", Amount: money.New(200_00, "USD"), Day: utcOn(2026, 3, 10),
	}); err != nil {
		t.Fatal(err)
	}
	marView := budgets.View{From: utcOn(2026, 3, 1), To: utcOn(2026, 3, 31)}
	p1, err := h.Budgets.Page(t.Context(), marView)
	if err != nil {
		t.Fatal(err)
	}
	if line1 := p1.Budgets[0]; line1.Free != money.New(300_00, "USD") {
		t.Errorf("after $200 partial of $700 bill in $1,000 budget: PaidByTransfer=%v BillsDue=%v Free=%v, want Free=$300.00", line1.PaidByTransfer, line1.BillsDue.Amount, line1.Free)
	}
	now = utcOn(2026, 3, 12).Add(12 * time.Hour)
	if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{
		ID: "part2", FromAccountID: "checking", ToAccountID: "car", Amount: money.New(500_00, "USD"), Day: utcOn(2026, 3, 12),
	}); err != nil {
		t.Fatal(err)
	}
	p2, err := h.Budgets.Page(t.Context(), marView)
	if err != nil {
		t.Fatal(err)
	}
	if line2 := p2.Budgets[0]; line2.PaidByTransfer != money.New(700_00, "USD") || line2.Free != money.New(300_00, "USD") {
		t.Errorf("after $200+$500=$700 paid in full: PaidByTransfer=%v Free=%v, want $700.00 / $300.00", line2.PaidByTransfer, line2.Free)
	}
	now = utcOn(2026, 4, 1).Add(12 * time.Hour)
	cl, err := h.Budgets.Closing(t.Context(), utcOn(2026, 3, 15), "")
	if err != nil {
		t.Fatal(err)
	}
	if cl.Left.Amount != money.New(300_00, "USD") {
		t.Errorf("March Closing Left = %v, want $300.00", cl.Left.Amount)
	}
}

// What a budget still holds back for the bill of a debt is what Bills has: also for a payment that came before
// the first of the month, for one that made up for the month before, and when less is owed than the bill.
func TestBudgetsHoldBackWhatBillsStillAskFor(t *testing.T) {
	for name, c := range map[string]struct {
		pays map[string]int64 // by day
		due  int64            // in April
	}{
		"nothing for April":            {map[string]int64{"2026-03-03": 700_00}, 700_00},
		"four days early":              {map[string]int64{"2026-03-03": 700_00, "2026-03-30": 700_00}, 0},
		"a part, four days early":      {map[string]int64{"2026-03-03": 700_00, "2026-03-30": 200_00}, 500_00},
		"March was paid in April":      {map[string]int64{"2026-04-01": 700_00}, 700_00},
		"nearly everything was paid":   {map[string]int64{"2026-03-03": 16_000_00}, 200_00},
		"in two parts, one of them on": {map[string]int64{"2026-03-03": 700_00, "2026-03-29": 300_00, "2026-04-01": 400_00}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			now := utcOn(2026, 3, 1).Add(12 * time.Hour)
			h := carHousehold(t, &now, 700_00, 3, 700_00)
			if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.due", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				bill, err := kernel.Require(tx, kernel.Recurring, "bill")
				if err != nil {
					return err
				}
				bill.NextDue, bill.PaysAccountID = utcOn(2026, 3, 3), "car"
				car, err := kernel.Require(tx, kernel.Accounts, "car")
				if err != nil {
					return err
				}
				car.InterestRateAPR = nil
				return errors.Join(kernel.Put(tx, kernel.Recurring, bill), kernel.Put(tx, kernel.Accounts, car))
			}}); err != nil {
				t.Fatal(err)
			}
			for _, day := range slices.Sorted(maps.Keys(c.pays)) {
				on, err := time.Parse(time.DateOnly, day)
				if err != nil {
					t.Fatal(err)
				}
				now = on.Add(12 * time.Hour)
				if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: day, FromAccountID: "checking", ToAccountID: "car", Amount: money.New(c.pays[day], "USD"), Day: on}); err != nil {
					t.Fatal(err)
				}
			}
			now = utcOn(2026, 4, 1).Add(12 * time.Hour)
			page, err := h.Budgets.Page(t.Context(), budgets.View{From: utcOn(2026, 4, 1), To: utcOn(2026, 4, 30)})
			if err != nil {
				t.Fatal(err)
			}
			list, err := h.Recurring.Page(t.Context(), recurring.View{})
			if err != nil {
				t.Fatal(err)
			}
			bills := int64(0)
			for _, due := range list.Forecast.Events {
				if due.Day.Equal(utcOn(2026, 4, 3)) {
					bills -= due.Amount.Amount
				}
			}
			if got := page.Budgets[0].BillsDue.Amount.Amount; got != c.due || bills != c.due {
				t.Errorf("Budgets hold back %d and Bills ask for %d, by hand it is %d", got, bills, c.due)
			}
		})
	}
}
