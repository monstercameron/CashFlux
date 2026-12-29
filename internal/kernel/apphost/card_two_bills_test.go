// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
)

// TestTheMonthlyBillOfACardStaysBesideAYearlyOne is about a card with a monthly bill that is its payment and a yearly bill
// for something extra. In January both are due. The monthly one was missing there, in Bills and in all that is worked out from
// them, while the app went on to book it.
func TestTheMonthlyBillOfACardStaysBesideAYearlyOne(t *testing.T) {
	for _, itself := range []bool{true, false} {
		for _, yearly := range []time.Time{onDay(2027, 1, 3), onDay(2027, 1, 8), onDay(2027, 1, 20)} {
			t.Run(fmt.Sprint(itself, yearly.Format(" 2 January")), func(t *testing.T) {
				h := newBooks(t)
				h.now = onDay(2026, 12, 10).Add(9 * time.Hour)
				h.account("chk", "chk", domain.TypeChecking, "USD", 9_000_000)
				h.account("visa", "visa", domain.TypeCreditCard, "USD", -9_000_000)
				form, err := h.h.Accounts.Form(h.ctx, "visa")
				h.ok(err)
				form.Edit.MinPayment, form.Edit.DueDay = dollars(74_16), 6
				_, err = h.h.Accounts.Edit(h.ctx, form.Edit)
				h.ok(err)
				bill := func(id string, amount int64, cadence domain.RecurringCadence, first time.Time) {
					_, err := h.h.Recurring.Add(h.ctx, recurring.Draft{ID: id, Name: id, Amount: dollars(-amount), Cadence: cadence, NextDue: first, AccountID: "chk", PaysAccountID: "visa", PostsItself: itself})
					h.ok(err)
				}
				bill("monthly", 213_34, domain.CadenceMonthly, onDay(2027, 1, 8))
				bill("yearly", 111_06, domain.CadenceYearly, yearly)
				open := map[string]int64{}
				for _, d := range h.asked(onDay(2027, 2, 10)) {
					open[d.BillID+d.Day.Format(" 01-02")] = d.Amount.Amount
				}
				want := map[string]int64{"recurring:monthly 01-08": -213_34, "recurring:yearly" + yearly.Format(" 01-02"): -111_06, "recurring:monthly 02-08": -213_34}
				if fmt.Sprint(open) != fmt.Sprint(want) {
					t.Errorf("open are %v, want %v", open, want)
				}
			})
		}
	}
}
