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

// TestTheBillsOfASmallCardComeToWhatIsOwed is about a card without a payment of its own, whose bill begins in the next month.
// The due dates of the bill together pay off exactly what is owed. The card was taken to ask for a payment itself this month,
// which paid it off in the books alone: the first due dates of the bill were too low, too few or gone.
func TestTheBillsOfASmallCardComeToWhatIsOwed(t *testing.T) {
	for _, owed := range []int64{100_00, 347_01, 523_50, 900_00} {
		for every, most := range map[domain.RecurringCadence]int{domain.CadenceWeekly: 9, domain.CadenceBiweekly: 5, domain.CadenceSemimonthly: 5, domain.CadenceMonthly: 3} {
			h := newBooks(t)
			h.now = onDay(2028, 6, 17).Add(9 * time.Hour)
			h.account("chk", "chk", domain.TypeChecking, "USD", 9_000_000)
			h.account("visa", "visa", domain.TypeCreditCard, "USD", -owed)
			_, err := h.h.Recurring.Add(h.ctx, recurring.Draft{ID: "card", Name: "card", Amount: dollars(-174_50), Cadence: every, NextDue: onDay(2028, 7, 23), AccountID: "chk", PaysAccountID: "visa"})
			h.ok(err)
			list, sum := h.asked(onDay(2028, 9, 23)), int64(0)
			for _, d := range list {
				sum -= d.Amount.Amount
			}
			if want := min(owed, int64(most)*174_50); sum != want || len(list) != int((want+174_49)/174_50) {
				t.Errorf("a card that owes %d with a bill %s: %d due dates come to %d, want %d", owed, every, len(list), sum, want)
			}
		}
	}
}
