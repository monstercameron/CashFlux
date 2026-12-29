// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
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
