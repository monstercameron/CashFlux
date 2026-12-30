// SPDX-License-Identifier: MIT

package payoff

import (
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"testing"
)

func TestPlansWithPaymentsAheadMatchTheProvedModel(t *testing.T) {
	vectors(t, "debt-ahead.tsv", 17, func(v []int64) {
		strategy := Snowball
		if v[0] == 1 {
			strategy = Avalanche
		}
		var debts []Debt
		for i := range 3 {
			in := v[2+4*i:]
			debts = append(debts, Debt{ID: strconv.Itoa(i), Balance: in[0], AprPercent: float64(in[1]) / 100, MinPayment: in[2], Ahead: in[3]})
		}
		plan, ok, err := BuildPlanChecked(debts, v[1], strategy)
		if err != nil || ok != (v[14] > 0) || int64(plan.Months) != v[14] || plan.TotalInterest != v[15] || plan.TotalPaid != v[16] {
			t.Errorf("%v: %d months, interest %d, paid %d, ends %v, %v; the model says %v", v[:14], plan.Months, plan.TotalInterest, plan.TotalPaid, ok, err, v[14:])
		}
	})
}

// Each month of each debt ties out, and the months add up to the plan.
func TestTheMonthsOfAPlanAddUp(t *testing.T) {
	vectors(t, "debt-ahead.tsv", 17, func(v []int64) {
		var debts []Debt
		for i := range 3 {
			in := v[2+4*i:]
			debts = append(debts, Debt{Balance: in[0], AprPercent: float64(in[1]) / 100, MinPayment: in[2], Ahead: in[3]})
		}
		plan, ok := BuildPlan(debts, v[1], Avalanche)
		if !ok {
			return
		}
		left := make([]int64, plan.Months)
		for i, d := range plan.Debts {
			owed, interest, paid := debts[i].Balance, int64(0), int64(0)
			for k, row := range d.Rows {
				if owed += row.Interest - row.Paid; owed != row.Left {
					t.Fatalf("%v: month %d of debt %d leaves %d, not %d", v[:14], k+1, i, row.Left, owed)
				}
				interest, paid, left[k] = interest+row.Interest, paid+row.Paid, left[k]+row.Left
			}
			if owed != 0 || len(d.Rows) != d.Month || interest != d.Interest || paid != d.Paid {
				t.Fatalf("%v: debt %d: %d left after %d months, interest %d, paid %d; %+v", v[:14], i, owed, len(d.Rows), interest, paid, d)
			}
		}
		if !slices.Equal(left, plan.Schedule) {
			t.Fatalf("%v: %v is not %v", v[:14], left, plan.Schedule)
		}
	})
}

// The example on https://en.wikipedia.org/wiki/Debt_snowball_method, which leaves interest out: credit card
// A $250 at $25 a month, credit card B $500 at $26, a car $2,500 at $150 and a loan $5,000 at $200, with
// $100 extra. It is done after 17 months. In month 5 the article pays $496 of the $501: B needs only $146 and
// the $5 that are left go nowhere. They go to the car here, so it has $5 less from then on.
func TestPublishedSnowball(t *testing.T) {
	plan, ok := BuildPlan([]Debt{
		{Name: "Card A", Balance: 250, MinPayment: 25}, {Name: "Card B", Balance: 500, MinPayment: 26},
		{Name: "Car", Balance: 2500, MinPayment: 150}, {Name: "Loan", Balance: 5000, MinPayment: 200},
	}, 100, Snowball)
	if !ok || plan.Months != 17 || !slices.Equal(plan.Order, []string{"Card A", "Card B", "Car", "Loan"}) || !slices.Equal(plan.ClearedMonths, []int{2, 5, 11, 17}) {
		t.Fatalf("%+v", plan)
	}
	for i, want := range [][]int64{
		{125, 0}, {474, 448, 297, 146, 0}, {2350, 2200, 2050, 1900, 1745, 1444}, {4800, 4600, 4400, 4200, 4000, 3800},
	} {
		for k, left := range want {
			if got := plan.Debts[i].Rows[k].Left; got != left {
				t.Errorf("%s has %d left after month %d, want %d", plan.Debts[i].Name, got, k+1, left)
			}
		}
	}
}

// rateFirstIsCheapest checks that the order by rate costs no more interest than the order by balance and
// takes no longer. Interest is rounded to a whole cent for each debt and month, and what one rounding
// adds earns interest itself, so with small debts beside a large one the order by rate can come out a few
// dollars dearer (TestRoundingCanDecideBetweenTheOrders). The rule is about the orders and not about the
// rounding, so it is checked in millionths of a cent, where all the roundings together are below a cent.
func rateFirstIsCheapest(t *testing.T, debts []Debt, extra int64) {
	t.Helper()
	const fine = 1_000_000
	scaled := slices.Clone(debts)
	for i := range scaled {
		scaled[i].Balance *= fine
		scaled[i].MinPayment *= fine
		scaled[i].Ahead *= fine
	}
	rate, okRate := BuildPlan(scaled, extra*fine, Avalanche)
	size, okSize := BuildPlan(scaled, extra*fine, Snowball)
	if !okRate || !okSize {
		t.Fatalf("%+v: a plan does not end", debts)
	}
	if rate.TotalInterest >= size.TotalInterest+fine || rate.Months > size.Months {
		t.Errorf("%+v, %d extra: %d in %d months by rate, %d in %d by balance", debts, extra, rate.TotalInterest, rate.Months, size.TotalInterest, size.Months)
	}
}

func FuzzTheHighestRateFirstIsCheapest(f *testing.F) {
	f.Add(uint32(500000), uint32(120000), uint32(900000), uint16(2499), uint16(740), uint16(1900), uint16(30), uint32(20000))
	f.Fuzz(func(t *testing.T, a, b, c uint32, ra, rb, rc, share uint16, extra uint32) {
		debts := make([]Debt, 0, 3)
		for _, in := range [][2]int64{{int64(a), int64(ra)}, {int64(b), int64(rb)}, {int64(c), int64(rc)}} {
			balance, rate := in[0]%10_000_000+1, in[1]%4000
			debts = append(debts, Debt{Balance: balance, AprPercent: float64(rate) / 100, MinPayment: balance*rate/120000 + balance/int64(share%90+10) + 1})
		}
		rateFirstIsCheapest(t, debts, int64(extra%1_000_000))
	})
}

func TestTheHighestRateFirstIsCheapest(t *testing.T) {
	r := rand.New(rand.NewPCG(334, 1))
	for range 10_000 {
		debts, extra := randomDebts(r)
		rateFirstIsCheapest(t, debts, extra)
	}
}

// Two small cards beside a large debt: in whole cents the order by rate costs 3.26 more over 175 months.
func TestRoundingCanDecideBetweenTheOrders(t *testing.T) {
	debts := []Debt{
		{Balance: 1908, AprPercent: 23.48, MinPayment: 151}, {Balance: 2242, AprPercent: 21.68, MinPayment: 155},
		{Balance: 970475, AprPercent: 31.72, MinPayment: 25725},
	}
	rate, _ := BuildPlan(debts, 1, Avalanche)
	size, _ := BuildPlan(debts, 1, Snowball)
	if rate.TotalInterest-size.TotalInterest != 326 || rate.Months != 175 || size.Months != 175 {
		t.Errorf("%d in %d months by rate, %d in %d by balance", rate.TotalInterest, rate.Months, size.TotalInterest, size.Months)
	}
	rateFirstIsCheapest(t, debts, 1)
}

func TestTheFirstMonthsOfAnyPlan(t *testing.T) {
	debts := []Debt{{ID: "card", Balance: 100000, AprPercent: 24, MinPayment: 1000, Ahead: 400}, {ID: "gone"}, {ID: "loan", Balance: 5000, MinPayment: 2500}}
	got, err := Months(debts, 0, Avalanche, 2)
	want := []DebtOutcome{
		{ID: "card", Interest: 4028, Paid: 1600, Rows: []DebtMonth{{2000, 600, 101400, 600}, {2028, 1000, 102428, 1000}}},
		{ID: "loan", Month: 2, Paid: 5000, Rows: []DebtMonth{{0, 2500, 2500, 2500}, {0, 2500, 0, 2500}}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	// By itself the card costs 2000 a month and gets 1000: it never ends, and still has a next payment.
	alone, err := Months(debts[:1], 0, Avalanche, 1)
	if _, ends := BuildPlan(debts[:1], 0, Avalanche); ends || err != nil || alone[0].Rows[0] != want[0].Rows[0] {
		t.Errorf("ends %v, %+v, %v", ends, alone, err)
	}
	plan, _ := BuildPlan(debts, 5000, Snowball)
	if all, err := Months(debts, 5000, Snowball, MaxPaymentMonths); err != nil || !reflect.DeepEqual(all, plan.Debts) {
		t.Errorf("%+v, %v; the plan has %+v", all, err, plan.Debts)
	}
	for name, bad := range map[string][]Debt{
		"rate":     {{Balance: 1, AprPercent: math.NaN()}},
		"balances": {{Balance: math.MaxInt64}, {Balance: 1}},
		"minimums": {{Balance: 1, MinPayment: math.MaxInt64}, {Balance: 1, MinPayment: 1}},
		"interest": {{Balance: math.MaxInt64, AprPercent: 1200}},
	} {
		if _, err := Months(bad, 0, Avalanche, 1); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
