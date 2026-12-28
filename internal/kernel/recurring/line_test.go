// SPDX-License-Identifier: MIT

package recurring

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestTheLineEndsWhereNobodyKnowsTheBalance(t *testing.T) {
	due := func(on time.Time, amount money.Money, known bool) Due {
		out := Due{}
		out.Name, out.Day, out.Amount = on.Format(time.DateOnly), on, amount
		if known {
			out.Value = &amount
		}
		return out
	}
	f := Forecast{NextIncome: day(3, 20), Days: []Balance{{Day: day(3, 18), Amount: usd(500)}, {Day: day(3, 19), Amount: usd(400)}, {Day: day(3, 20), Amount: usd(900)}}}
	f.Start.Amount, f.Overdrawn.Amount = usd(700), usd(0)
	f.Events = []Due{due(day(3, 19), usd(-100), true), due(day(3, 20), usd(-5), true), due(day(3, 20), usd(505), true)}
	if f.StopsAt() != nil || len(f.KnownDays()) != 3 || f.Opens() != usd(700) {
		t.Errorf("all is known: stops at %v, %d days, opens with %v", f.StopsAt(), len(f.KnownDays()), f.Opens())
	}
	if pay := f.Income(); pay == nil || pay.Amount != usd(505) {
		t.Errorf("the next income: %+v", pay)
	}
	f.Overdrawn.Amount = usd(200)
	if f.Opens() != usd(500) {
		t.Errorf("with an overdrawn account it opens with %v", f.Opens())
	}
	f.Events = append(f.Events[:1:1], due(day(3, 19), money.New(-9, "CHF"), false))
	if stop := f.StopsAt(); stop == nil || stop.Amount.Currency != "CHF" || len(f.KnownDays()) != 1 || f.Income() != nil {
		t.Errorf("francs stop it: %+v, %d days, income %v", stop, len(f.KnownDays()), f.Income())
	}
	f.Events[1].Day = day(3, 18)
	if len(f.KnownDays()) != 0 || f.Opens() != usd(700) {
		t.Errorf("francs today: %d days, opens with %v", len(f.KnownDays()), f.Opens())
	}
	f.Events[1].Day = day(4, 1)
	if len(f.KnownDays()) != 3 {
		t.Errorf("francs after the last day: %d days", len(f.KnownDays()))
	}
}
