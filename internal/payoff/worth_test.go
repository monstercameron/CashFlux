// SPDX-License-Identifier: MIT

package payoff

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func worthOf(t *testing.T, num, den int64) money.Rate {
	t.Helper()
	r, err := money.NewRate(num, den)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A debt by itself goes down as its own loan does, in whatever currency the plan is.
func TestADebtInAnotherCurrencyIsPaidOffAsItsLoan(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 119402))
	worths := []money.Rate{worthOf(t, 67, 100), worthOf(t, 325, 1000), worthOf(t, 113, 100), worthOf(t, 1, 1000), worthOf(t, 919, 1)}
	for i := range 1500 {
		d := Debt{Balance: 1 + random.Int64N(5_000_000), AprPercent: float64(random.IntN(2400)) / 100, Worth: worths[random.IntN(len(worths))],
			MoreMonths: random.IntN(4) - 1}
		d.MinPayment = 1 + d.Balance/int64(5+random.IntN(150))
		if random.IntN(3) == 0 {
			d.Ahead = random.Int64N(d.MinPayment)
		}
		if random.IntN(4) == 0 {
			d.Later = []RateStep{{Payment: 2 + random.IntN(20), APRPercent: float64(random.IntN(1500)) / 100}}
		}
		loan, err := Amortize(Loan{Balance: d.Balance, APRPercent: d.AprPercent, Payment: d.MinPayment, First: march, Later: d.Later, MoreMonths: d.MoreMonths, Ahead: d.Ahead})
		if err != nil {
			t.Fatal(err)
		}
		plan, ok, err := BuildPlanChecked([]Debt{d}, 0, Avalanche)
		if err != nil || ok != loan.Clears {
			t.Fatalf("case %d %+v: plan ends %v (%v), the loan %v", i, d, ok, err, loan.Clears)
		}
		if !ok {
			continue
		}
		rows := plan.Debts[0].Own()
		if len(rows) != len(loan.Rows) {
			t.Fatalf("case %d %+v: %d months, the loan has %d", i, d, len(rows), len(loan.Rows))
		}
		for k, row := range loan.Rows {
			if rows[k].Paid != row.PaymentMinor || rows[k].Interest != row.InterestMinor || rows[k].Left != row.BalanceMinor {
				t.Fatalf("case %d %+v month %d: %+v, the loan has %+v", i, d, k+1, rows[k], row)
			}
		}
	}
}

// Several debts in several currencies add up each in its own, and no month takes more than the budget.
func TestDebtsInSeveralCurrenciesShareOneBudget(t *testing.T) {
	random := rand.New(rand.NewPCG(8, 0))
	worths := []money.Rate{{}, worthOf(t, 67, 100), worthOf(t, 325, 1000), worthOf(t, 919, 1), worthOf(t, 1, 5000)}
	ended := 0
	for i := range 600 {
		var debts []Debt
		budget := random.Int64N(30_000)
		extra := budget
		for range 2 + random.IntN(3) {
			d := Debt{Balance: 1 + random.Int64N(900_000), AprPercent: float64(random.IntN(2400)) / 100, Worth: worths[random.IntN(len(worths))]}
			d.MinPayment = 1 + d.Balance/int64(5+random.IntN(60))
			least, err := d.costs(d.MinPayment)
			if err != nil {
				t.Fatal(err)
			}
			budget += least
			debts = append(debts, d)
		}
		by := Strategy(random.IntN(2))
		plan, ok, err := BuildPlanChecked(debts, extra, by)
		if err != nil {
			t.Fatal(err)
		}
		if sum, sumOK, err := PlanSummaryChecked(debts, extra, by); err != nil || sumOK != ok || ok && (sum.TotalInterest != plan.TotalInterest || sum.Months != plan.Months) {
			t.Fatalf("case %d: the summary is %+v %v %v, the plan %d %d", i, sum, sumOK, err, plan.TotalInterest, plan.Months)
		}
		if !ok {
			continue
		}
		ended++
		paid := make([]int64, plan.Months)
		for k, out := range plan.Debts {
			owed := debts[k].Balance
			for m, row := range out.Own() {
				if owed += row.Interest - row.Paid; row.Left != owed || owed < 0 {
					t.Fatalf("case %d debt %d month %d: %+v, by hand %d is left", i, k, m+1, row, owed)
				}
				worth, err := debts[k].In(row.Paid)
				if err != nil {
					t.Fatal(err)
				}
				paid[m] += worth
			}
			if owed != 0 {
				t.Fatalf("case %d debt %d: %d is left", i, k, owed)
			}
		}
		for m, sum := range paid {
			if sum > budget+int64(len(debts)) { // each amount is rounded to the money of the plan by itself
				t.Fatalf("case %d month %d: %d was paid of a budget of %d", i, m+1, sum, budget)
			}
		}
	}
	if ended < 300 {
		t.Fatalf("only %d plans ended", ended)
	}
}

// What does not fit is an error, and not a wrong amount: a balance with its interest, and one that is too much in the
// currency of the plan.
func TestADebtInAnotherCurrencyThatDoesNotFit(t *testing.T) {
	for name, d := range map[string]Debt{
		"interest": {Balance: math.MaxInt64, AprPercent: 12, MinPayment: 100, Worth: worthOf(t, 1, 1000)},
		"balance":  {Balance: math.MaxInt64 / 2, MinPayment: 100, Worth: worthOf(t, 113, 10)},
		"minimum":  {Balance: 100, MinPayment: math.MaxInt64 / 2, Worth: worthOf(t, 113, 10)},
		"ahead":    {Balance: 100, MinPayment: 100, Ahead: math.MaxInt64 / 2, Worth: worthOf(t, 113, 10)},
	} {
		if _, _, err := BuildPlanChecked([]Debt{d}, 0, Avalanche); err == nil {
			t.Errorf("%s: a plan with it succeeded", name)
		}
		if _, err := Months([]Debt{d}, 0, Snowball, 2); err == nil {
			t.Errorf("%s: its first months succeeded", name)
		}
	}
	big := Debt{Name: "big", Balance: math.MaxInt64 / 2, Worth: worthOf(t, 113, 10)}
	if got := FocusOrder([]Debt{big, {Name: "small", Balance: 1}}, Snowball); len(got) != 2 || got[0] != "small" {
		t.Errorf("order %v, want the one that is worth more than any amount last", got)
	}
}
