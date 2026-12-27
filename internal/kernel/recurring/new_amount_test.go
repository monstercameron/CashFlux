// SPDX-License-Identifier: MIT

package recurring

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// A new amount is for what is due from today on. What was due before keeps the amount of its day, so that a month
// that was paid late stays paid. Another next date marks what was paid before it. One undo takes all of that back.
func TestANewAmountKeepsWhatWasPaid(t *testing.T) {
	price := func(api API) (kernel.Receipt, error) {
		return api.AcceptPrice(t.Context(), PriceChange{ID: "car-bill", Price: usd(60000)})
	}
	edit := func(change func(*Form)) func(api API) (kernel.Receipt, error) {
		return func(api API) (kernel.Receipt, error) {
			form, err := api.Form(t.Context(), "car-bill")
			if err != nil {
				return kernel.Receipt{}, err
			}
			change(&form)
			return api.Edit(t.Context(), form)
		}
	}
	for name, c := range map[string]struct {
		do    func(api API) (kernel.Receipt, error)
		next  time.Time
		marks int
		// january is what the first due date asks for.
		january int64
	}{
		"a price that is accepted": {price, day(1, 31), 0, -48000},
		"an amount in the form":    {edit(func(f *Form) { f.Amount = usd(-60000) }), day(1, 31), 0, -48000},
		"another next date":        {edit(func(f *Form) { f.NextDue = day(2, 28) }), day(2, 28), 1, -48000},
		"another name":             {edit(func(f *Form) { f.Name = "Honda" }), day(1, 31), 0, -48000},
		"money that comes in":      {edit(func(f *Form) { f.Amount, f.PaysAccountID = usd(60000), "" }), day(1, 31), 0, 60000},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := setup(t, carBill(func(b *domain.Recurring) { b.PaysAccountID, b.NextDue = "car", day(1, 31) }))
			mustDo(t, f, func(tx *kernel.Tx) error {
				car, err := kernel.Require(tx, kernel.Accounts, "car")
				if err != nil {
					return err
				}
				car.DueDayOfMonth = 31
				if err := kernel.Put(tx, kernel.Accounts, car); err != nil {
					return err
				}
				if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{ID: "sent", AccountID: "chk", Date: day(2, 10),
					Amount: usd(-48000), TransferAccountID: "car", TransferGroupID: "g"}); err != nil {
					return err
				}
				return kernel.Create(tx, kernel.Transactions, domain.Transaction{ID: "late", AccountID: "car", Date: day(2, 10),
					Amount: usd(48000), TransferAccountID: "chk", TransferGroupID: "g"})
			})
			before := f.Store.Dump()
			receipt, err := c.do(api)
			if err != nil {
				t.Fatal(err)
			}
			got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Recurring, error) {
				return kernel.Require(r, kernel.Recurring, "car-bill")
			})
			if err != nil || !got.NextDue.Equal(c.next) || got.Advance().NextDue.Before(got.NextDue) {
				t.Errorf("it is due on %v, %v", got.NextDue, err)
			}
			if got.AmountOn(day(1, 31)) != usd(c.january) || got.AmountOn(day(4, 30)) != got.Amount {
				t.Errorf("January asks for %v, and April for %v", got.AmountOn(day(1, 31)), got.AmountOn(day(4, 30)))
			}
			if name != "another next date" && got.DueOn(day(4, 30)).DueDay != 31 {
				t.Error("it is not a bill of the 31st any more")
			}
			raw, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
				raw, _, err := kernel.Value(r, kernel.Values, bills.PaidKey)
				return raw, err
			})
			if err != nil || strings.Count(raw, "2026-01-31") != c.marks {
				t.Errorf("paid are %s, %v", raw, err)
			}
			if _, err := f.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(f.Store.Dump(), before) {
				t.Error("undo left something behind")
			}
		})
	}
}

// Income has no payments to keep, and neither has a bill whose rhythm is not known: only the amount changes.
func TestANewAmountOfOtherItemsMovesNothing(t *testing.T) {
	pay := bill("pay", day(2, 15))
	pay.Amount = usd(300000)
	odd := bill("odd", day(2, 15))
	odd.Cadence = "now and then"
	f, api := setup(t, pay, odd)
	for _, id := range []string{"pay", "odd"} {
		if _, err := api.AcceptPrice(t.Context(), PriceChange{ID: id, Price: usd(310000)}); err != nil {
			t.Fatal(id, err)
		}
		got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Recurring, error) {
			return kernel.Require(r, kernel.Recurring, id)
		})
		if err != nil || !got.NextDue.Equal(day(2, 15)) || max(got.Amount.Amount, -got.Amount.Amount) != 310000 {
			t.Errorf("%s is %v on %v, %v", id, got.Amount, got.NextDue, err)
		}
	}
}

// Today both amounts held: a due date of today that is paid stays paid, and an open one has the new amount. An
// amount that is corrected before anything was due leaves nothing behind.
func TestANewAmountOnADueDate(t *testing.T) {
	for name, c := range map[string]struct {
		due, created time.Time
		paid         bool
		today        int64
		past         int
	}{
		"paid today":          {day(3, 18), day(1, 1), true, -48000, 1},
		"open today":          {day(3, 18), day(3, 1), false, -60000, 0},
		"a new bill":          {day(3, 10), day(3, 15), false, -60000, 0},
		"due later":           {day(3, 20), day(3, 1), false, -60000, 0},
		"dealt with before":   {day(3, 20), day(1, 1), false, -60000, 1},
		"due before, and new": {day(3, 16), day(3, 15), false, -60000, 1},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := setup(t, carBill(func(b *domain.Recurring) { b.PaysAccountID, b.NextDue, b.CreatedAt = "car", c.due, c.created }))
			if c.paid {
				if _, err := api.MarkPaid(t.Context(), bills.RecurringBill("car-bill"), c.due); err != nil {
					t.Fatal(err)
				}
			}
			for _, price := range []int64{55000, 60000} { // the second one on the same day changes nothing about the past
				if _, err := api.AcceptPrice(t.Context(), PriceChange{ID: "car-bill", Price: usd(price)}); err != nil {
					t.Fatal(err)
				}
			}
			got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Recurring, error) {
				return kernel.Require(r, kernel.Recurring, "car-bill")
			})
			if err != nil || got.AmountOn(day(3, 18)) != usd(c.today) || len(got.PastAmounts) != c.past || got.AmountOn(day(4, 18)) != usd(-60000) {
				t.Errorf("today it asks for %v after %v, %v", got.AmountOn(day(3, 18)), got.PastAmounts, err)
			}
			if c.past > 0 && got.PastAmounts[0].Amount != usd(-48000) {
				t.Errorf("it was %v", got.PastAmounts)
			}
		})
	}
}
