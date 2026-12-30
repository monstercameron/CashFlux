// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
)

// expects compares what Accounts expects an account to hold on a day.
func (h *books) expects(id string, day time.Time, want int64) {
	h.t.Helper()
	got, err := h.h.Accounts.Details(h.ctx, id, 6)
	h.ok(err)
	is := h.balance(id).Amount
	for _, d := range got.Ahead {
		if !d.Day.After(day) {
			is = d.Amount.Amount
		}
	}
	if is != want {
		h.t.Errorf("%s is expected to hold %d on %s, want %d", id, is, day.Format(time.DateOnly), want)
	}
}

// movesTo is a workflow that moves dollars from savings to a debt once a month from a day on.
func (h *books) movesTo(debt string, amount int64, first time.Time) {
	h.t.Helper()
	_, err := h.h.Workflows.Add(h.ctx, workflows.Draft{ID: "w", Name: "w", On: true, Start: workflows.Start{Kind: workflows.StartScheduled, Every: workflows.Monthly, FirstDay: first},
		Actions: []workflows.Action{{Kind: workflows.ActionTransfer, FromAccountID: "sav", ToAccountID: debt, Amount: new(dollars(amount))}}})
	h.ok(err)
}

// billFor adds a bill that pays a debt from checking.
func (h *books) billFor(debt string, amount int64, cadence domain.RecurringCadence, first time.Time, itself bool) {
	h.t.Helper()
	_, err := h.h.Recurring.Add(h.ctx, recurring.Draft{ID: "bill", Name: "bill", Amount: dollars(-amount), Cadence: cadence, NextDue: first, AccountID: "chk", PaysAccountID: debt, PostsItself: itself})
	h.ok(err)
}

func booksOfMay(t *testing.T) *books {
	h := newBooks(t)
	h.now = onDay(2026, 5, 10).Add(9 * time.Hour)
	h.account("chk", "chk", domain.TypeChecking, "USD", 1_000_00)
	h.account("sav", "sav", domain.TypeSavings, "USD", 5_000_00)
	return h
}

// TestAYearlyBillOfACardAsksForNoMoreThanIsLeft is worked out by hand. A card that owes $250 has one bill of $200 a year, on
// 25 May. $100 go to the card on 20 May, so $150 are left of it: Checking goes from $1,000 to $850, not to $800. When
// $300 go to the card it owes nothing any more, and Checking keeps its $1,000.
func TestAYearlyBillOfACardAsksForNoMoreThanIsLeft(t *testing.T) {
	for _, entered := range []bool{false, true} {
		for sent, want := range map[int64]int64{100_00: 850_00, 300_00: 1_000_00, 20_00: 800_00} {
			h := booksOfMay(t)
			h.account("visa", "visa", domain.TypeCreditCard, "USD", -250_00)
			h.billFor("visa", 200_00, domain.CadenceYearly, onDay(2026, 5, 25), false)
			if entered {
				_, err := h.h.Accounts.Transfer(h.ctx, accounts.Transfer{ID: "t", FromAccountID: "sav", ToAccountID: "visa", Amount: dollars(sent), Day: onDay(2026, 5, 20)})
				h.ok(err)
			} else {
				h.movesTo("visa", sent, onDay(2026, 5, 20))
			}
			h.expects("chk", onDay(2026, 5, 31), want)
			if !entered {
				continue
			}
			page, err := h.h.Recurring.Page(h.ctx, recurring.View{From: h.now, To: onDay(2026, 5, 31)})
			h.ok(err)
			listed := int64(0)
			for _, d := range page.Agenda.Dues {
				if d.BillID != "" {
					listed -= d.Amount.Amount
				}
			}
			if listed != 1_000_00-want {
				t.Errorf("after a transfer of %d Bills lists %d of the bill, want %d", sent, listed, 1_000_00-want)
			}
		}
	}
}

// TestALoanIsPaidOffWithTheInterestOfTheDaysAhead is worked out by hand. A loan of $1,200 at 12 % is charged 1 % a month,
// $12.00 with the transfer of $300 on 1 June. So $912 are left on it, and the bill of $1,000 on 2 June asks for
// that much. $900 were expected: the interest that comes with a transfer of a workflow was forgotten.
func TestALoanIsPaidOffWithTheInterestOfTheDaysAhead(t *testing.T) {
	h := booksOfMay(t)
	h.account("loan", "loan", domain.TypeLoan, "USD", -1_200_00)
	form, err := h.h.Accounts.Form(h.ctx, "loan")
	h.ok(err)
	form.Edit.APR = new(12.0)
	_, err = h.h.Accounts.Edit(h.ctx, form.Edit)
	h.ok(err)
	h.billFor("loan", 1_000_00, domain.CadenceMonthly, onDay(2026, 6, 2), false)
	h.movesTo("loan", 300_00, onDay(2026, 6, 1))
	h.expects("chk", onDay(2026, 6, 5), 1_000_00-912_00)
}

// TestTheAppBooksABillBeforeItsWorkflows is worked out by hand. A card owes $250. On 20 May the app books its bill of $200 by itself
// and then a workflow moves $100 to the card. So Checking goes from $1,000 to $800. For a bill that somebody pays, the
// transfer is there first and pays $100 of it: Checking goes to $900.
func TestTheAppBooksABillBeforeItsWorkflows(t *testing.T) {
	for itself, want := range map[bool]int64{true: 800_00, false: 900_00} {
		h := booksOfMay(t)
		h.account("visa", "visa", domain.TypeCreditCard, "USD", -250_00)
		h.billFor("visa", 200_00, domain.CadenceMonthly, onDay(2026, 5, 20), itself)
		h.movesTo("visa", 100_00, onDay(2026, 5, 20))
		h.expects("chk", onDay(2026, 5, 25), want)
		h.now = onDay(2026, 5, 20).Add(9 * time.Hour)
		h.runDue()
		left := h.balance("chk").Amount
		for _, d := range h.asked(h.now) {
			left += d.Amount.Amount
		}
		if left != want {
			t.Errorf("Checking holds %d once the bill is paid on its day, want %d", left, want)
		}
	}
}

// TestAWorkflowThatWaitsForABillStopsWithTheDebt is worked out by hand. A card owes $250, and the app books $100 for it every two
// weeks from 20 May on. A workflow adds $75 from savings each time. On 20 May $175 are paid and on 3 June the bill
// of the last $75. The workflow follows it once more, and nothing is due on 17 June. So savings go from $5,000 to $4,850.
// A third transfer was expected, for a bill that never comes.
func TestAWorkflowThatWaitsForABillStopsWithTheDebt(t *testing.T) {
	h := booksOfMay(t)
	h.account("visa", "visa", domain.TypeCreditCard, "USD", -250_00)
	h.billFor("visa", 100_00, domain.CadenceBiweekly, onDay(2026, 5, 20), true)
	_, err := h.h.Workflows.Add(h.ctx, workflows.Draft{ID: "w", Name: "w", On: true, Start: workflows.Start{Kind: workflows.StartBillDue},
		Actions: []workflows.Action{{Kind: workflows.ActionTransfer, FromAccountID: "sav", ToAccountID: "visa", Amount: new(dollars(75_00))}}})
	h.ok(err)
	h.expects("sav", onDay(2026, 7, 31), 4_850_00)
	h.expects("chk", onDay(2026, 7, 31), 825_00)
	for range 80 {
		h.now = h.now.AddDate(0, 0, 1)
		h.runDue()
	}
	if sav, chk := h.balance("sav").Amount, h.balance("chk").Amount; sav != 4_850_00 || chk != 825_00 {
		t.Errorf("savings hold %d and Checking %d after these days, want 485000 and 82500", sav, chk)
	}
}

// TestABillInYenAsksForTheYenThatAreLeft is worked out by hand. A bill of 20,518 yen for a card is due on 25 May. On 20 May
// a workflow sends 3,295 yen to the card. So 17,223 yen are left of the bill, whatever that is in dollars.
func TestABillInYenAsksForTheYenThatAreLeft(t *testing.T) {
	h := booksOfMay(t)
	h.rate("JPY", "0.0067")
	h.account("yen", "yen", domain.TypeChecking, "JPY", 500_000)
	h.account("visa", "visa", domain.TypeCreditCard, "USD", -5_000_00)
	_, err := h.h.Recurring.Add(h.ctx, recurring.Draft{ID: "bill", Name: "bill", Amount: money.New(-20_518, "JPY"), Cadence: domain.CadenceMonthly, NextDue: onDay(2026, 5, 25), AccountID: "yen", PaysAccountID: "visa"})
	h.ok(err)
	_, err = h.h.Workflows.Add(h.ctx, workflows.Draft{ID: "w", Name: "w", On: true, Start: workflows.Start{Kind: workflows.StartScheduled, Every: workflows.Monthly, FirstDay: onDay(2026, 5, 20)},
		Actions: []workflows.Action{{Kind: workflows.ActionTransfer, FromAccountID: "yen", ToAccountID: "visa", Amount: new(money.New(3_295, "JPY"))}}})
	h.ok(err)
	h.expects("yen", onDay(2026, 5, 31), 500_000-3_295-17_223)
}
