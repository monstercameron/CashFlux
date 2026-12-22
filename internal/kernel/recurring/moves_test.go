// SPDX-License-Identifier: MIT

package recurring

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// The rent does not fit before the pay of the 25th, and does after it.
func TestMoves(t *testing.T) {
	pay := called("pay", "Pay", usd(200000), day(3, 25))
	card := called("tv", "TV", usd(-1000), day(3, 21))
	card.AccountID = "car"
	f, api := setup(t, called("rent", "Rent", usd(-90000), day(3, 20)), called("late", "Late", usd(-1000), day(3, 10)), pay, card)
	kerneltest.Seed(t, f, kernel.Transactions, spend("start", "Start", day(3, 1), usd(50000)))
	rent := bills.RecurringBill("rent")
	moves, err := api.Moves(t.Context(), rent, day(3, 20))
	if err != nil || len(moves) != 32 || !moves[0].Day.Equal(day(3, 18)) || !moves[31].Day.Equal(day(4, 18)) {
		t.Fatalf("%d moves, %v", len(moves), err)
	}
	page := pageOf(t, api, View{})
	same := moves[2]
	if !reflect.DeepEqual(same.Days, page.Forecast.Days) || same.Low != page.Forecast.Low || same.Case != page.Opening.Case || !same.Gain.IsZero() || same.Case != CaseRunsOut {
		t.Errorf("on its own day: %+v", same)
	}
	for _, m := range moves {
		// 500.00 less the late 10.00, and the rent of 900.00 until the pay of 2,000.00 comes.
		low := int64(-41000)
		if !m.Day.Before(day(3, 25)) {
			low = 49000
		}
		if m.Low.Amount != usd(low) || m.Gain != usd(low+41000) || (m.Case == CaseRunsOut) != (low < 0) || m.Days[31].Amount != page.Forecast.End {
			t.Errorf("on %s: low %v, gain %v, %s", m.Day.Format(time.DateOnly), m.Low, m.Gain, m.Case)
		}
	}
	if again := pageOf(t, api, View{}); fmt.Sprint(again) != fmt.Sprint(page) {
		t.Error("asking changed the page")
	}
	late, err := api.Moves(t.Context(), bills.RecurringBill("late"), day(3, 10))
	if err != nil || !late[0].Gain.IsZero() || late[0].Low != page.Forecast.Low {
		t.Errorf("the late one: %+v, %v", late, err)
	}
	if moves, err := api.Moves(t.Context(), bills.RecurringBill("tv"), day(3, 21)); err != nil || moves != nil {
		t.Errorf("one on a card: %+v, %v", moves, err)
	}
	for _, c := range []Bill{{ID: rent, Due: day(3, 21)}, {Due: day(3, 25)}, {ID: "gone", Due: day(3, 20)}, {ID: "car", Due: day(3, 20)}} {
		_, err := api.Moves(t.Context(), c.ID, c.Due)
		refused(t, err, ProblemNotDue)
	}
}
