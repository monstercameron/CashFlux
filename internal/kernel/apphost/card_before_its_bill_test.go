// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
)

// TestTheLastPaymentBeforeABillBeginsIsPaidOnce is about a card that was paid by hand on the 25th of each month. On 20
// October the household adds a bill for it that begins in November. The payment of 25 October is still listed on its own
// day, so paying it settles that one, and the first due date of the bill stays open. It was taken for the bill, on whose
// day of the month nothing was due any more, and October stayed open however often it was paid.
func TestTheLastPaymentBeforeABillBeginsIsPaidOnce(t *testing.T) {
	for _, bill := range []int64{219_77, 250_00} {
		for _, first := range []time.Time{onDay(2026, 11, 6), onDay(2026, 11, 14), onDay(2026, 11, 29)} {
			for _, paidBefore := range []bool{true, false} {
				t.Run(fmt.Sprint(bill, first.Format(" 2 January "), paidBefore), func(t *testing.T) {
					h := newBooks(t)
					h.now = onDay(2026, 5, 20).Add(9 * time.Hour)
					h.account("chk", "chk", domain.TypeChecking, "USD", 9_000_000)
					h.account("visa", "visa", domain.TypeCreditCard, "USD", -9_000_000)
					form, err := h.h.Accounts.Form(h.ctx, "visa")
					h.ok(err)
					form.Edit.MinPayment, form.Edit.DueDay = dollars(219_77), 25
					_, err = h.h.Accounts.Edit(h.ctx, form.Edit)
					h.ok(err)
					h.now = onDay(2026, 10, 20).Add(9 * time.Hour)
					pays := func(m time.Month) {
						_, err := h.h.Accounts.Transfer(h.ctx, accounts.Transfer{ID: m.String(), FromAccountID: "chk", ToAccountID: "visa", Amount: dollars(219_77), Day: onDay(2026, m, 25)})
						h.ok(err)
					}
					for m := time.May; paidBefore && m < time.October; m++ {
						pays(m)
					}
					_, err = h.h.Recurring.Add(h.ctx, recurring.Draft{ID: "card", Name: "card", Amount: dollars(-bill), Cadence: domain.CadenceMonthly, NextDue: first, AccountID: "chk", PaysAccountID: "visa"})
					h.ok(err)
					h.now = onDay(2026, 10, 25).Add(9 * time.Hour)
					h.lists("before the payment", onDay(2026, 11, 29), fmt.Sprintf("visa 2026-10-25 %d, recurring:card %s %d", -219_77, first.Format(time.DateOnly), -bill))
					pays(time.October)
					h.lists("after the payment", onDay(2026, 11, 29), fmt.Sprintf("recurring:card %s %d", first.Format(time.DateOnly), -bill))
				})
			}
		}
	}
}

// TestMoneyForACardIsNotKeptForAMonthThatNobodyIsAskedAbout is about a card without a payment of its own. Its bill comes
// every week from 14 June on, and the household added it in May. Something was paid in May and again on 12 June. No list ever
// asked for the card in May, so what came in June pays the bill of June.
func TestMoneyForACardIsNotKeptForAMonthThatNobodyIsAskedAbout(t *testing.T) {
	h := newBooks(t)
	h.now = onDay(2026, 5, 8).Add(9 * time.Hour)
	h.account("chk", "chk", domain.TypeChecking, "USD", 9_000_000)
	h.account("visa", "visa", domain.TypeCreditCard, "USD", -9_000_000)
	_, err := h.h.Recurring.Add(h.ctx, recurring.Draft{ID: "card", Name: "card", Amount: dollars(-149_42), Cadence: domain.CadenceWeekly, NextDue: onDay(2026, 6, 14), AccountID: "chk", PaysAccountID: "visa"})
	h.ok(err)
	for _, on := range []time.Time{onDay(2026, 5, 12), onDay(2026, 6, 12)} {
		h.now = on.Add(9 * time.Hour)
		_, err := h.h.Accounts.Transfer(h.ctx, accounts.Transfer{ID: on.Format(time.DateOnly), FromAccountID: "chk", ToAccountID: "visa", Amount: dollars(35_24), Day: on})
		h.ok(err)
	}
	h.lists("after 12 June", onDay(2026, 6, 21), fmt.Sprintf("recurring:card 2026-06-14 %d, recurring:card 2026-06-21 %d", -114_18, -149_42))
}

// asked is what the app says is to be paid or comes in up to a day.
func (h *books) asked(to time.Time) (list []dues.Due) {
	h.t.Helper()
	_, err := kernel.Query(h.ctx, h.h.Kernel, func(r kernel.Reader) (struct{}, error) {
		book, err := dues.Read(r, h.h.Kernel.Now())
		if err == nil {
			list, err = book.Ahead(to)
		}
		return struct{}{}, err
	})
	h.ok(err)
	return list
}

// lists compares what is still to be paid up to a day.
func (h *books) lists(when string, to time.Time, want string) {
	h.t.Helper()
	got := ""
	for _, d := range h.asked(to) {
		if d.State == dues.Open {
			got += fmt.Sprintf(", %s %s %d", d.BillID, d.Day.Format(time.DateOnly), d.Amount.Amount)
		}
	}
	if len(got) > 2 {
		got = got[2:]
	}
	if got != want {
		h.t.Errorf("%s: %s, want %s", when, got, want)
	}
}
