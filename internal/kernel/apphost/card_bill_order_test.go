// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
)

// TestCardBillAddedOnDueDayGuardsEarlierMonths checks the boundary of commit 9308b1997 where a
// recurring bill for a card (starting next month on a different day of month) is added ON the
// card's own due day. A payment in September between the bill's day (5th) and the card's day (25th)
// still settles September rather than counting toward October.
func TestCardBillAddedOnDueDayGuardsEarlierMonths(t *testing.T) {
	h := newBooks(t)
	h.now = onDay(2026, 8, 1).Add(9 * time.Hour)
	h.account("chk", "chk", domain.TypeChecking, "USD", 9_000_00)
	h.account("visa", "visa", domain.TypeCreditCard, "USD", -9_000_00)
	form, err := h.h.Accounts.Form(h.ctx, "visa")
	h.ok(err)
	form.Edit.MinPayment, form.Edit.DueDay = dollars(200_00), 25
	_, err = h.h.Accounts.Edit(h.ctx, form.Edit)
	h.ok(err)

	// Pay September on Sep 20 (after the 5th, before the 25th).
	h.now = onDay(2026, 9, 20).Add(9 * time.Hour)
	_, err = h.h.Accounts.Transfer(h.ctx, accounts.Transfer{ID: "sep", FromAccountID: "chk", ToAccountID: "visa", Amount: dollars(200_00), Day: onDay(2026, 9, 20)})
	h.ok(err)

	// Add the monthly bill ON Oct 25 (first == added), starting Nov 5.
	h.now = onDay(2026, 10, 25).Add(9 * time.Hour)
	_, err = h.h.Recurring.Add(h.ctx, recurring.Draft{ID: "card", Name: "card", Amount: dollars(-200_00), Cadence: domain.CadenceMonthly, NextDue: onDay(2026, 11, 5), AccountID: "chk", PaysAccountID: "visa"})
	h.ok(err)

	// Sep 20 paid September, so Oct 25 is STILL open in full (not already settled by Sep 20!).
	h.lists("before Oct 25 payment", onDay(2026, 11, 10), "visa 2026-10-25 -20000, recurring:card 2026-11-05 -20000")
	// Paying Oct 25 settles October, leaving Nov 5 open in full.
	_, err = h.h.Accounts.Transfer(h.ctx, accounts.Transfer{ID: "oct", FromAccountID: "chk", ToAccountID: "visa", Amount: dollars(200_00), Day: onDay(2026, 10, 25)})
	h.ok(err)
	h.lists("after Oct 25 payment", onDay(2026, 11, 10), "recurring:card 2026-11-05 -20000")
}

// TestSameDayManualAndAutopostBillsRespectAutopostFirst checks the order within a day from commit
// 4d8e0badf: when a debt owes $250 and has both a manual monthly bill ($100) and an autopost yearly
// bill ($150) on the same day alongside a same-day workflow transfer ($150), the autopost bill books
// first ($150), then the workflow transfer arrives ($150, paying the debt off), leaving $0 for the
// manual bill.
func TestSameDayManualAndAutopostBillsRespectAutopostFirst(t *testing.T) {
	h := booksOfMay(t)
	h.account("visa", "visa", domain.TypeCreditCard, "USD", -250_00)
	_, err := h.h.Recurring.Add(h.ctx, recurring.Draft{ID: "a-manual", Name: "Manual", Amount: dollars(-100_00), Cadence: domain.CadenceMonthly, NextDue: onDay(2026, 5, 20), AccountID: "chk", PaysAccountID: "visa", PostsItself: false})
	h.ok(err)
	_, err = h.h.Recurring.Add(h.ctx, recurring.Draft{ID: "z-auto", Name: "Auto", Amount: dollars(-150_00), Cadence: domain.CadenceYearly, NextDue: onDay(2026, 5, 20), AccountID: "chk", PaysAccountID: "visa", PostsItself: true})
	h.ok(err)
	h.movesTo("visa", 150_00, onDay(2026, 5, 20))

	// Real order (autopost first): z-auto books $150 -> owes $50; workflow moves $100 -> paid off;
	// a-manual asks $0. Checking goes $1,000 -> $850 (not $900).
	h.expects("chk", onDay(2026, 5, 25), 850_00)
	h.now = onDay(2026, 5, 20).Add(9 * time.Hour)
	h.runDue()
	left := h.balance("chk").Amount
	for _, d := range h.asked(h.now) {
		if d.AccountID == "chk" {
			left += d.Amount.Amount
		}
	}
	if left != 850_00 {
		t.Errorf("Checking holds %d after May 20 runs, want 85000", left)
	}
}
