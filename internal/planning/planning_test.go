// SPDX-License-Identifier: MIT

package planning

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func curveOf(t *testing.T, p domain.Plan) []int64 {
	t.Helper()
	curve, err := ProjectChecked(p)
	if err != nil {
		t.Fatal(err)
	}
	return curve
}

func summaryOf(t *testing.T, p domain.Plan) Summary {
	t.Helper()
	summary, err := EvaluateChecked(p)
	if err != nil {
		t.Fatal(err)
	}
	return summary
}

func endOf(t *testing.T, p domain.Plan) int64 { return summaryOf(t, p).EndBalance }

func monthlyOf(t *testing.T, p domain.Plan) int64 { return summaryOf(t, p).MonthlyNet }

func runwayOf(t *testing.T, p domain.Plan) (float64, bool) {
	s := summaryOf(t, p)
	return s.RunwayMonths, s.Depletes
}

func recItem(label string, amt int64) domain.PlanItem {
	return domain.PlanItem{Label: label, Kind: domain.PlanItemRecurring, Amount: amt}
}

func oneItem(label string, month int, amt int64) domain.PlanItem {
	return domain.PlanItem{Label: label, Kind: domain.PlanItemOneTime, Month: month, Amount: amt}
}

func TestProjectRecurringAndOneTime(t *testing.T) {
	p := domain.Plan{
		StartBalance:  100000, // $1000.00
		HorizonMonths: 3,
		Items: []domain.PlanItem{
			recItem("Savings", 50000),        // +$500/mo
			recItem("Subscriptions", -10000), // -$100/mo  => net +400/mo
			oneItem("Bonus", 2, 200000),      // +$2000 in month 2
		},
	}
	got := curveOf(t, p)
	// net +40000/mo; month 2 also gets the +200000 bonus.
	want := []int64{140000, 380000, 420000}
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("month %d = %d, want %d (full %v)", i+1, got[i], want[i], got)
		}
	}
}

func TestMonthlyNetExcludesOneTime(t *testing.T) {
	p := domain.Plan{Items: []domain.PlanItem{
		recItem("In", 30000),
		recItem("Out", -12000),
		oneItem("Windfall", 1, 999999), // must not count toward monthly net
	}}
	if got := monthlyOf(t, p); got != 18000 {
		t.Errorf("MonthlyNet = %d, want 18000", got)
	}
}

func TestEndBalance(t *testing.T) {
	p := domain.Plan{StartBalance: 5000, HorizonMonths: 4, Items: []domain.PlanItem{recItem("Save", 1000)}}
	if got := endOf(t, p); got != 9000 {
		t.Errorf("EndBalance = %d, want 9000", got)
	}
}

func TestEndBalanceIncludesOneTimeItems(t *testing.T) {
	p := domain.Plan{
		StartBalance:  5000,
		HorizonMonths: 3,
		Items: []domain.PlanItem{
			recItem("Save", 1000),
			oneItem("Repair", 2, -2500),
		},
	}
	if got := endOf(t, p); got != 5500 {
		t.Errorf("EndBalance with one-time item = %d, want 5500", got)
	}
}

func TestEndBalanceNoHorizonReturnsStart(t *testing.T) {
	p := domain.Plan{StartBalance: 7777, HorizonMonths: 0, Items: []domain.PlanItem{recItem("Save", 1000)}}
	if got := endOf(t, p); got != 7777 {
		t.Errorf("EndBalance with no horizon = %d, want 7777 (start)", got)
	}
}

func TestProjectEmptyHorizon(t *testing.T) {
	if got := curveOf(t, domain.Plan{StartBalance: 100, HorizonMonths: 0}); got != nil {
		t.Errorf("empty horizon = %v, want nil", got)
	}
}

// ─── FP-T3a: growth and rate-of-return ───────────────────────────────────────

func growItem(label string, amt int64, growthPct float64) domain.PlanItem {
	return domain.PlanItem{
		ID: label, Label: label, Kind: domain.PlanItemRecurring,
		Amount: amt, AnnualGrowthPct: growthPct,
	}
}

// A raise arrives in one month; the eleven months before it are unaffected.
// Smoothing would misstate every intermediate month to make the end come out.
func TestARaiseLandsOnItsAnniversaryNotSmoothly(t *testing.T) {
	p := domain.Plan{HorizonMonths: 24, Items: []domain.PlanItem{growItem("salary", 100_000, 10)}}
	curve := curveOf(t, p)
	// Months 1–12 are year 0: a flat 100,000 a month.
	if curve[0] != 100_000 {
		t.Errorf("month 1 = %d, want 100000", curve[0])
	}
	if curve[11] != 1_200_000 {
		t.Errorf("month 12 = %d, want 12 months at the un-raised amount", curve[11])
	}
	// Month 13 opens year 1 and adds the raised figure.
	if got := curve[12] - curve[11]; got != 110_000 {
		t.Errorf("month 13 added %d, want the raised 110000", got)
	}
}

func TestGrowthCompoundsOnTheAlreadyRaisedAmount(t *testing.T) {
	// A 10% raise in year two is 10% of 110, not of 100.
	p := domain.Plan{HorizonMonths: 36, Items: []domain.PlanItem{growItem("salary", 100_000, 10)}}
	curve := curveOf(t, p)
	year2 := curve[12] - curve[11]
	year3 := curve[24] - curve[23]
	if year2 != 110_000 {
		t.Errorf("year 2 monthly = %d, want 110000", year2)
	}
	if year3 != 121_000 {
		t.Errorf("year 3 monthly = %d, want 121000 (compounded, not 120000)", year3)
	}
}

func TestAShrinkingItemIsAllowed(t *testing.T) {
	// Negative growth is real — a subscription being wound down, a loan payment
	// falling — and clamping it would silently model something else.
	p := domain.Plan{HorizonMonths: 24, Items: []domain.PlanItem{growItem("cost", -50_000, -20)}}
	curve := curveOf(t, p)
	y1 := curve[0]
	y2 := curve[12] - curve[11]
	if y2 <= y1 {
		t.Errorf("a -20%% growth on a -50000 cost should shrink the outflow: %d then %d", y1, y2)
	}
	if y2 != -40_000 {
		t.Errorf("year 2 = %d, want -40000", y2)
	}
}

func TestReturnAppliesToTheOpeningBalanceNotTheClosingOne(t *testing.T) {
	// Crediting a return on money that arrives during the month would pay a full
	// month's return on a deposit made on the last day.
	p := domain.Plan{HorizonMonths: 1, StartBalance: 1_200_000, AnnualReturnPct: 12,
		Items: []domain.PlanItem{recItem("deposit", 1_000_000)}}
	curve := curveOf(t, p)
	// The twelfth root of 1.12 is 1.00948879, so the opening 1,200,000 earns 11,387; then the deposit lands.
	if curve[0] != 1_200_000+11_387+1_000_000 {
		t.Errorf("month 1 = %d, want the return on the OPENING balance only", curve[0])
	}
}

// A positive rate on a negative balance would make debt shrink by itself — the
// most flattering possible bug.
func TestANegativeBalanceEarnsNothing(t *testing.T) {
	p := domain.Plan{HorizonMonths: 3, StartBalance: -500_000, AnnualReturnPct: 12}
	curve := curveOf(t, p)
	for i, v := range curve {
		if v != -500_000 {
			t.Fatalf("month %d = %d, want the debt untouched at -500000", i+1, v)
		}
	}
}

// A year brings the percentage that was typed, and not more. It used to bring 12.68% (#687).
func TestTwelveMonthsBringTheYearlyReturn(t *testing.T) {
	p := domain.Plan{HorizonMonths: 24, StartBalance: 100_000_000, AnnualReturnPct: 12}
	curve := curveOf(t, p)
	if curve[0] != 100_948_879 {
		t.Errorf("month 1 = %d, want 100948879", curve[0])
	}
	// Every month is rounded once, so a year can be off by a few cents.
	for month, want := range map[int]int64{12: 112_000_000, 24: 125_440_000} {
		if got := curve[month-1]; got < want-12 || got > want+12 {
			t.Errorf("month %d = %d, want about %d", month, got, want)
		}
	}
}

func TestGrowthAndReturnComposeWithoutHorizonSurprises(t *testing.T) {
	p := domain.Plan{HorizonMonths: 0, StartBalance: 500_000, AnnualReturnPct: 8,
		Items: []domain.PlanItem{growItem("salary", 100_000, 3)}}
	if got := curveOf(t, p); len(got) != 0 {
		t.Errorf("a zero horizon projected %d months, want none", len(got))
	}
	if got := endOf(t, p); got != 500_000 {
		t.Errorf("end balance = %d, want the start balance when nothing is projected", got)
	}
}

func TestOneTimeItemsIgnoreGrowth(t *testing.T) {
	// A single payment in month 7 has no year over which to grow.
	it := oneItem("bonus", 7, 50_000)
	it.AnnualGrowthPct = 50
	p := domain.Plan{HorizonMonths: 24, AnnualReturnPct: 0, Items: []domain.PlanItem{it}}
	curve := curveOf(t, p)
	if curve[6]-curve[5] != 50_000 {
		t.Errorf("month 7 added %d, want the un-grown 50000", curve[6]-curve[5])
	}
	// And it happens once.
	if curve[23] != 50_000 {
		t.Errorf("end = %d, want a single 50000", curve[23])
	}
}
