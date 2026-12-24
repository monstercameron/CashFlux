// SPDX-License-Identifier: MIT

package runway

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func usd() currency.Rates {
	return currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.10})}
}

func rec(label string, minor int64, code string, cad domain.RecurringCadence, due time.Time) domain.Recurring {
	return domain.Recurring{Label: label, Amount: money.New(minor, code), Cadence: cad, NextDue: due}
}

func TestEventsOffsetsSignsAndCadence(t *testing.T) {
	from := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	recs := []domain.Recurring{
		rec("rent", -100000, "USD", domain.CadenceMonthly, time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)),
		rec("pay", 50000, "USD", domain.CadenceWeekly, time.Date(2026, 6, 3, 0, 0, 0, 0, time.UTC)),
	}
	ev, err := Events(recs, from, 30, usd())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// rent: once (Jun 10 = day 9). pay: Jun 3,10,17,24 = days 2,9,16,23.
	if len(ev) != 5 {
		t.Fatalf("got %d events, want 5: %+v", len(ev), ev)
	}
	var rentDays, payDays []int
	for _, e := range ev {
		switch e.Label {
		case "rent":
			rentDays = append(rentDays, e.Day)
			if e.Amount != -100000 {
				t.Errorf("rent amount = %d, want -100000", e.Amount)
			}
		case "pay":
			payDays = append(payDays, e.Day)
			if e.Amount != 50000 {
				t.Errorf("pay amount = %d, want 50000", e.Amount)
			}
		}
	}
	if len(rentDays) != 1 || rentDays[0] != 9 {
		t.Errorf("rent days = %v, want [9]", rentDays)
	}
	if !equalInts(payDays, []int{2, 9, 16, 23}) {
		t.Errorf("pay days = %v, want [2 9 16 23]", payDays)
	}
}

func TestEventsFastForwardsStaleSchedule(t *testing.T) {
	from := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	// NextDue is a week before `from`; weekly → first in-range occurrence is Jun 1.
	recs := []domain.Recurring{rec("gym", -5000, "USD", domain.CadenceWeekly, time.Date(2026, 5, 25, 0, 0, 0, 0, time.UTC))}
	ev, err := Events(recs, from, 10, usd())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Jun 1 (day 0), Jun 8 (day 7); Jun 15 is out of the 10-day horizon.
	days := []int{}
	for _, e := range ev {
		days = append(days, e.Day)
		if e.Amount != -5000 {
			t.Errorf("amount = %d, want -5000", e.Amount)
		}
	}
	if !equalInts(days, []int{0, 7}) {
		t.Errorf("days = %v, want [0 7]", days)
	}
}

func TestEventsConvertsToBase(t *testing.T) {
	from := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	// -100.00 EUR at 1 EUR = 1.10 USD → -110.00 USD = -11000 minor.
	recs := []domain.Recurring{rec("eu sub", -10000, "EUR", domain.CadenceMonthly, time.Date(2026, 6, 5, 0, 0, 0, 0, time.UTC))}
	ev, err := Events(recs, from, 30, usd())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ev) != 1 || ev[0].Amount != -11000 {
		t.Fatalf("got %+v, want one event of -11000 (base USD)", ev)
	}
}

func TestProjectFlagsBreach(t *testing.T) {
	from := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	// Start with $200; a $300 bill on day 5 drops the balance below a $0 buffer.
	recs := []domain.Recurring{rec("bill", -30000, "USD", domain.CadenceYearly, time.Date(2026, 6, 6, 0, 0, 0, 0, time.UTC))}
	p, err := Project(20000, recs, from, 30, 0, usd())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !p.WillBreach() || p.BreachDay != 5 {
		t.Errorf("BreachDay = %d (breach=%v), want day 5", p.BreachDay, p.WillBreach())
	}
	if p.BreachShortfall != 10000 {
		t.Errorf("BreachShortfall = %d, want 10000", p.BreachShortfall)
	}
}

func TestEventsEmptyHorizon(t *testing.T) {
	from := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	recs := []domain.Recurring{rec("x", -100, "USD", domain.CadenceWeekly, from)}
	if ev, err := Events(recs, from, 0, usd()); err != nil || ev != nil {
		t.Errorf("empty horizon should yield no events, got %+v (err %v)", ev, err)
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestDaysToNextInflow(t *testing.T) {
	from := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)

	t.Run("finds the first paycheck day", func(t *testing.T) {
		recs := []domain.Recurring{
			rec("Rent", -140000, "USD", domain.CadenceMonthly, time.Date(2026, 7, 3, 0, 0, 0, 0, time.UTC)),
			rec("Pay", 300000, "USD", domain.CadenceMonthly, time.Date(2026, 7, 16, 0, 0, 0, 0, time.UTC)),
		}
		d, err := DaysToNextInflow(recs, from, 45, usd())
		if err != nil {
			t.Fatalf("DaysToNextInflow: %v", err)
		}
		if d != 15 { // Jul 16 is 15 days after Jul 1
			t.Errorf("days = %d, want 15", d)
		}
	})

	t.Run("no inflow in horizon falls back to the horizon", func(t *testing.T) {
		recs := []domain.Recurring{rec("Rent", -140000, "USD", domain.CadenceMonthly, time.Date(2026, 7, 3, 0, 0, 0, 0, time.UTC))}
		d, _ := DaysToNextInflow(recs, from, 30, usd())
		if d != 30 {
			t.Errorf("days = %d, want 30 (horizon, no inflow)", d)
		}
	})

	t.Run("clamps to at least 1", func(t *testing.T) {
		recs := []domain.Recurring{rec("Pay", 300000, "USD", domain.CadenceMonthly, from)} // inflow today
		d, _ := DaysToNextInflow(recs, from, 30, usd())
		if d != 1 {
			t.Errorf("days = %d, want 1 (inflow today clamps to 1)", d)
		}
	})
}

// ─── LF-6: runway at the current burn ────────────────────────────────────────

func TestDaysAtBurn(t *testing.T) {
	// $3,000 liquid against $1,500 a month = 60 days.
	if got, ok := DaysAtBurn(300000, 150000); !ok || got != 60 {
		t.Errorf("DaysAtBurn = %d,%v want 60,true", got, ok)
	}
	// Partial days truncate — "lasts 44 days" must not round up into a day the
	// money does not cover.
	if got, ok := DaysAtBurn(220000, 150000); !ok || got != 44 {
		t.Errorf("DaysAtBurn = %d,%v want 44,true", got, ok)
	}
	if got, ok := MonthsAtBurn(300000, 150000); !ok || got != 2 {
		t.Errorf("MonthsAtBurn = %d,%v want 2,true", got, ok)
	}
}

// Spending nothing means the balance does not run down. Reporting 0 days would
// say the exact opposite of what is true.
func TestDaysAtBurnRefusesToAnswerWithNoBurn(t *testing.T) {
	for _, burn := range []int64{0, -5000} {
		if got, ok := DaysAtBurn(300000, burn); ok {
			t.Errorf("burn %d produced %d days — 'not running down' is not a number", burn, got)
		}
	}
}

// An overdrawn balance has already arrived; zero days reads as a forecast rather
// than a current fact, so the caller is made to say which.
func TestDaysAtBurnRefusesToAnswerWhenAlreadyNegative(t *testing.T) {
	if got, ok := DaysAtBurn(-1, 150000); ok {
		t.Errorf("an overdrawn balance produced %d days", got)
	}
	// Exactly zero IS answerable: nothing left, burning something, zero days.
	if got, ok := DaysAtBurn(0, 150000); !ok || got != 0 {
		t.Errorf("a zero balance = %d,%v want 0,true", got, ok)
	}
}

// A household spending almost nothing should read "over ten years", not a
// five-figure day count that looks like a bug.
func TestDaysAtBurnIsCapped(t *testing.T) {
	got, ok := DaysAtBurn(1_000_000_000, 100)
	if !ok {
		t.Fatal("a tiny burn reported unknown")
	}
	if got != MaxBurnDays {
		t.Errorf("DaysAtBurn = %d, want the cap %d", got, MaxBurnDays)
	}
}
