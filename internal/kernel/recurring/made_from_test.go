// SPDX-License-Identifier: MIT

package recurring

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// A bill made from a payment keeps it under any name. It used to be found by its name only, so a bill
// that got a better name on the form stood there without its payment.
func TestABillKeepsThePaymentItWasMadeFrom(t *testing.T) {
	for _, tt := range []struct {
		name string
		paid time.Time
		next time.Time
		size int64
		want string
	}{
		{"same day of the month", day(3, 5), day(4, 5), -3000, "gym|2026-03-05"},
		{"due two days after it was paid", day(3, 5), day(4, 7), -3000, "gym|2026-03-07"},
		{"an old payment", day(1, 5), day(4, 5), -3000, "gym|2026-01-05"},
		{"another day altogether", day(3, 5), day(4, 20), -3000, "gym|2026-03-05"},
		{"due on the day it was paid", day(3, 5), day(3, 5), -3000, "gym|2026-03-05"},
		{"turned into income", day(3, 5), day(4, 5), 3000, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, api := setup(t)
			arrive(t, f, "paid", tt.paid, "SQ *IRONWORKS 0441", -3000)
			receipt, err := api.Add(t.Context(), Draft{ID: "gym", Name: "Gym", Amount: usd(tt.size), Cadence: domain.CadenceMonthly,
				NextDue: tt.next, AccountID: "chk", PaidWith: "paid"})
			if err != nil {
				t.Fatal(err)
			}
			got := links(t, f)
			if tt.want == "" && len(got) != 0 || tt.want != "" && (len(got) != 1 || got[tt.want] != "paid") {
				t.Fatalf("links = %v, want %q", got, tt.want)
			}
			if next := item(t, f, "gym").NextDue; !next.Equal(tt.next) {
				t.Errorf("next due %v, want %v", next, tt.next)
			}
			if _, err := f.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			if got := links(t, f); len(got) != 0 {
				t.Errorf("undo left %v", got)
			}
		})
	}
}

// The payment belongs to the closest due date of the rhythm. It used to be the latest one within four days,
// counted back without the day of the month: a weekly bill lost its next payment, and one of the 31st got
// its payment on a 28th that is no due date of it.
func TestANewBillGivesItsPaymentToTheClosestDueDate(t *testing.T) {
	for _, tt := range []struct {
		name    string
		cadence domain.RecurringCadence
		paid    time.Time
		next    time.Time
		want    string
	}{
		{"weekly, paid four days before the next one", domain.CadenceWeekly, day(3, 16), day(3, 20), "gym|2026-03-13"},
		{"weekly, paid a day early", domain.CadenceWeekly, day(3, 19), day(3, 20), "gym|2026-03-20"},
		{"daily", domain.CadenceDaily, day(3, 18), day(3, 19), "gym|2026-03-18"},
		{"the 31st, after a short month", domain.CadenceMonthly, day(1, 31), day(3, 31), "gym|2026-01-31"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, api := setup(t)
			arrive(t, f, "paid", tt.paid, "IRONWORKS", -3000)
			if _, err := api.Add(t.Context(), Draft{ID: "gym", Name: "Gym", Amount: usd(-3000), Cadence: tt.cadence,
				NextDue: tt.next, AccountID: "chk", PaidWith: "paid"}); err != nil {
				t.Fatal(err)
			}
			if got := links(t, f); len(got) != 1 || got[tt.want] != "paid" {
				t.Errorf("links = %v, want %q", got, tt.want)
			}
			page, err := api.Page(t.Context(), View{})
			if err != nil {
				t.Fatal(err)
			}
			want := tt.next
			if tt.want == "gym|"+tt.next.Format("2006-01-02") {
				want = want.AddDate(0, 0, 7)
			}
			if got := page.Items[0].NextDue; !got.Equal(want) {
				t.Errorf("the page says the next one is due on %v, want %v", got, want)
			}
		})
	}
}

// A payment that is gone or taken does not stand in the way of the bill.
func TestABillIsAddedWithoutAPaymentItCannotHave(t *testing.T) {
	f, api := setup(t, bill("old", day(3, 15)))
	arrive(t, f, "march", day(3, 16), "GYM", -3000)
	for id, paidWith := range map[string]string{"a": "march", "b": "nobody"} {
		d := draft(id)
		d.PaidWith = paidWith
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatalf("%s: %v", paidWith, err)
		}
	}
	if got := links(t, f); len(got) != 1 || got["old|2026-03-15"] != "march" {
		t.Errorf("links = %v", got)
	}
}
