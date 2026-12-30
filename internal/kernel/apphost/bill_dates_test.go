// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

// setRate changes what a euro is worth in dollars, as a person does it.
func setRate(t *testing.T, h *Host, code, worth string) kernel.Receipt {
	t.Helper()
	all, err := h.Settings.Currencies(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	edit := settings.RateEdit{RateDraft: settings.RateDraft{Code: code, Worth: worth, Day: h.Kernel.Now()}}
	for _, rate := range all.Rates {
		if rate.Code == code {
			edit.Stamp = rate.Stamp
		}
	}
	receipt, err := h.Settings.SetRate(t.Context(), edit)
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

// stillToPay is what the budget for the car waits for in a month.
func stillToPay(t *testing.T, h *Host, month time.Month) money.Money {
	t.Helper()
	page, err := h.Budgets.Page(t.Context(), budgets.View{From: utcOn(2026, month, 1), To: utcOn(2026, month+1, 0)})
	if err != nil || len(page.Budgets) != 1 {
		t.Fatalf("%d budgets, %v", len(page.Budgets), err)
	}
	return page.Budgets[0].BillsDue.Amount
}

// A bill of €500.00 was paid with $625.00 when a euro was $1.25. When a euro is $1.50 later, those are only
// €416.67, and every paid month was open again, on Bills and in the budget.
func TestAPaidBillStaysPaidWhenTheRateChanges(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	for name, change := range map[string]func(t *testing.T, h *Host) kernel.Receipt{
		"a euro is $1.50": func(t *testing.T, h *Host) kernel.Receipt { return setRate(t, h, "EUR", "1.5") },
		"nobody knows the rate": func(t *testing.T, h *Host) kernel.Receipt {
			all, err := h.Settings.Currencies(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			receipt, err := h.Settings.RemoveRate(t.Context(), "EUR", all.Rates[0].Stamp)
			if err != nil {
				t.Skip("a rate that is needed stays: ", err)
			}
			return receipt
		},
		"the lender asks for more": func(t *testing.T, h *Host) kernel.Receipt {
			receipt, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.loan", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				car, err := kernel.Require(tx, kernel.Accounts, "car")
				if err != nil {
					return err
				}
				car.MinPayment = usd(700_00)
				return kernel.Put(tx, kernel.Accounts, car)
			}})
			if err != nil {
				t.Fatal(err)
			}
			return receipt
		},
	} {
		t.Run(name, func(t *testing.T) {
			now := utcOn(2026, 4, 20).Add(12 * time.Hour)
			h := euroHousehold(t, &now, 16_200_00, 620_00, map[string]float64{"EUR": 1.25})
			if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.budget", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "car", Name: "Car", Kind: domain.KindExpense}); err != nil {
					return err
				}
				return kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "car", Name: "Car", CategoryID: "car", Period: domain.PeriodMonthly,
					Limit: usd(1_000_00), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, EffectiveFrom: utcOn(2026, 1, 1)})
			}}); err != nil {
				t.Fatal(err)
			}
			changeBill(t, h, "bill", func(item *domain.Recurring) { item.CategoryID = "car" })
			for i, day := range []time.Time{utcOn(2026, 3, 12), utcOn(2026, 4, 12)} {
				if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: string(rune('a' + i)), FromAccountID: "dollars", ToAccountID: "car", Amount: usd(625_00), Day: day}); err != nil {
					t.Fatal(err)
				}
			}
			paid := func(when string) {
				t.Helper()
				for day, left := range openBills(t, h) {
					if day < "05-01" {
						t.Errorf("%s Bills asks for %v on %s", when, left, day)
					}
				}
				if left := stillToPay(t, h, time.April); !left.IsZero() {
					t.Errorf("%s the budget waits for %v in April", when, left)
				}
			}
			paid("before")
			now = now.AddDate(0, 0, 1)
			receipt := change(t, h)
			paid("after")
			now = now.AddDate(0, 0, 1)
			paid("a day later")
			if _, err := h.Kernel.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			paid("after Undo")
		})
	}
}

// What comes after a change of the rate has the new one.
func TestAPaymentHasTheRateOfItsDay(t *testing.T) {
	now := utcOn(2026, 3, 12).Add(12 * time.Hour)
	h := euroHousehold(t, &now, 16_200_00, 620_00, map[string]float64{"EUR": 1.25})
	send := func(id string) {
		t.Helper()
		if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: id, FromAccountID: "dollars", ToAccountID: "car", Amount: money.New(630_00, "USD"), Day: now}); err != nil {
			t.Fatal(err)
		}
	}
	send("march")
	now = utcOn(2026, 4, 1).Add(12 * time.Hour)
	setRate(t, h, "EUR", "1.5")
	now = utcOn(2026, 4, 12).Add(12 * time.Hour)
	send("april") // €420.00
	if got := openBills(t, h); len(got) != 2 || got["04-12"] != money.New(-80_00, "EUR") || got["05-12"] != money.New(-500_00, "EUR") {
		t.Errorf("Bills lists %v", got)
	}
}

// The bill for March asked for $620.00. It got a new amount in April and March was paid after that: $80.00 of
// March stayed open for ever.
func TestAMonthThatIsPaidLateAsksForWhatItWas(t *testing.T) {
	now := utcOn(2026, 4, 1).Add(12 * time.Hour)
	h := carHousehold(t, &now, 620_00, 12, 620_00)
	changeBill(t, h, "bill", func(item *domain.Recurring) { item.PaysAccountID = "car" })
	form, err := h.Recurring.Form(t.Context(), "bill")
	if err != nil {
		t.Fatal(err)
	}
	form.Amount = money.New(-700_00, "USD")
	if _, err := h.Recurring.Edit(t.Context(), form); err != nil {
		t.Fatal(err)
	}
	if got := openBills(t, h); got["03-12"].Amount != -620_00 || got["04-12"].Amount != -700_00 {
		t.Errorf("Bills lists %v", got)
	}
	now = utcOn(2026, 4, 3).Add(12 * time.Hour)
	sendToCar(t, h, "late", now, 620_00)
	if got := openBills(t, h); len(got) != 2 || got["04-12"].Amount != -700_00 {
		t.Errorf("after March was paid Bills lists %v", got)
	}
	if left := stillToPay(t, h, time.April); left.Amount != 700_00 {
		t.Errorf("after March was paid the budget waits for %v in April", left)
	}
}

// March was paid on the 12th, and $300.00 of April came three days later. They counted for March, so April still
// asked for all of it. The same money a week later counted.
func TestWhatComesAfterAPaidBillIsForTheNextOne(t *testing.T) {
	for _, c := range []struct{ paid, part int }{{12, 12}, {12, 15}, {12, 17}, {12, 18}, {8, 10}, {8, 14}} {
		now := utcOn(2026, 3, 28).Add(12 * time.Hour)
		h := carHousehold(t, &now, 620_00, 12, 620_00)
		changeBill(t, h, "bill", func(item *domain.Recurring) { item.PaysAccountID = "car" })
		sendToCar(t, h, "march", utcOn(2026, 3, c.paid), 620_00)
		sendToCar(t, h, "part", utcOn(2026, 3, c.part), 300_00)
		if got := openBills(t, h); len(got) != 2 || got["04-12"].Amount != -320_00 || got["05-12"].Amount != -620_00 {
			t.Errorf("paid on day %d and a part on day %d: Bills lists %v", c.paid, c.part, got)
		}
	}
}
