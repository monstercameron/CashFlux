// SPDX-License-Identifier: MIT

package payoff

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"
)

var march = time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC)

// The rest of a schedule is the schedule of what is left then, with the rates from there on. So the day
// on which a debt ends does not jump when a new rate begins.
func TestAScheduleGoesOnAsItWasWorkedOut(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 9))
	for range 400 {
		loan := Loan{Balance: 1 + random.Int64N(30_000_000), APRPercent: float64(random.IntN(1200)) / 100, First: march, DueDay: 1 + random.IntN(31)}
		at := 2 + random.IntN(40)
		loan.Later = []RateStep{{Payment: at, APRPercent: float64(random.IntN(1500)) / 100}, {Payment: at + 1 + random.IntN(30), APRPercent: float64(random.IntN(1500)) / 100}}
		if random.IntN(2) == 0 {
			loan.Term = 1 + random.IntN(120)
		} else {
			loan.Payment = 1 + loan.Balance/int64(20+random.IntN(300))
		}
		whole, err := Amortize(loan)
		if err != nil {
			t.Fatal(err)
		}
		sum, err := Summarize(loan, 12)
		if err != nil || sum.Months != len(whole.Rows) || sum.Interest != whole.Interest || sum.Paid != whole.Paid || sum.Clears != whole.Clears || sum.Final != whole.Final || sum.Short != whole.Short {
			t.Fatalf("%+v: the summary is %+v, %v", loan, sum, err)
		}
		balance := loan.Balance
		for _, row := range whole.Rows {
			balance -= row.PrincipalMinor
			if row.PaymentMinor != row.PrincipalMinor+row.InterestMinor || row.BalanceMinor != balance || balance < 0 {
				t.Fatalf("%+v: %+v does not add up", loan, row)
			}
		}
		if len(whole.Rows) < at {
			continue
		}
		// The day the first new rate begins.
		rest := loan
		rest.Balance, rest.APRPercent, rest.First = whole.Rows[at-2].BalanceMinor, loan.Later[0].APRPercent, whole.Rows[at-1].Date
		rest.Later = []RateStep{{Payment: loan.Later[1].Payment - at + 1, APRPercent: loan.Later[1].APRPercent}}
		if loan.Term > 0 {
			rest.Term = loan.Term - at + 1
		}
		then, err := Amortize(rest)
		if err != nil || len(then.Rows) != len(whole.Rows)-at+1 || then.Final != whole.Final {
			t.Fatalf("%+v: %d payments are left, then %d, %v", loan, len(whole.Rows)-at+1, len(then.Rows), err)
		}
		for i, row := range then.Rows {
			row.PaymentNo += at - 1
			if row != whole.Rows[at-1+i] {
				t.Fatalf("%+v: payment %d is %+v, then %+v", loan, row.PaymentNo, whole.Rows[at-1+i], row)
			}
		}
	}
}

func TestARateThatChangesLater(t *testing.T) {
	home := Loan{Balance: 19_946_667, APRPercent: 4, Payment: 120_000, First: march, DueDay: 10}
	before, err := Amortize(home)
	if err != nil {
		t.Fatal(err)
	}
	home.Later = []RateStep{{Payment: 5, APRPercent: 6.5}}
	after, err := Amortize(home)
	if err != nil || !after.Clears || len(after.Rows) < len(before.Rows)+150 || after.Rows[3] != before.Rows[3] {
		t.Errorf("%d payments at 4%%, %d with 6.5%% later, %v", len(before.Rows), len(after.Rows), err)
	}
	if want := int64(math.Round(float64(after.Rows[3].BalanceMinor) * 0.065 / 12)); after.Rows[4].InterestMinor != want {
		t.Errorf("the fifth payment has %d of interest, not %d", after.Rows[4].InterestMinor, want)
	}

	// The payment covers the interest today and not from the third one on.
	home.Later = []RateStep{{Payment: 3, APRPercent: 9}}
	if never, err := Amortize(home); err != nil || never.Clears || len(never.Rows) != 0 || never.Short.Payment != 3 || never.Short.Interest <= home.Payment {
		t.Errorf("%+v, %v", never, err)
	}
	// It is the other way round: what is owed grows for two months, and then the loan ends.
	home.APRPercent, home.Later = 9, []RateStep{{Payment: 3, APRPercent: 3}}
	if ends, err := Amortize(home); err != nil || !ends.Clears || ends.Rows[1].BalanceMinor <= home.Balance || ends.Short != (Shortfall{}) {
		t.Errorf("clears %v, %v", ends.Clears, err)
	}

	// A payment that is worked out is worked out again, so the term stays.
	term, err := Amortize(Loan{Balance: 1_000_000, APRPercent: 4, Term: 60, First: march, Later: []RateStep{{Payment: 13, APRPercent: 8}}})
	if err != nil || len(term.Rows) != 60 || term.Final <= term.Payment || term.Rows[12].PaymentMinor != term.Final {
		t.Errorf("%d payments of %d and then %d, %v", len(term.Rows), term.Payment, term.Final, err)
	}
	if off := term.Rows[59].PaymentMinor - term.Final; off < -60 || off > 60 {
		t.Errorf("the last payment is off by %d", off)
	}
}

// A plan with one debt is its schedule, whatever its rate does, and the budget of a plan follows a payment
// that is worked out again.
func TestAPlanFollowsTheRates(t *testing.T) {
	random := rand.New(rand.NewPCG(4, 1))
	for range 300 {
		d := Debt{ID: "d", Balance: 1 + random.Int64N(5_000_000), AprPercent: float64(random.IntN(1500)) / 100,
			Later: []RateStep{{Payment: 2 + random.IntN(20), APRPercent: float64(random.IntN(1500)) / 100}, {Payment: 30, APRPercent: float64(random.IntN(1500)) / 100}}}
		if random.IntN(2) == 0 {
			d.Term = 1 + random.IntN(100)
			d.MinPayment, _ = LevelPayment(d.Balance, d.AprPercent, d.Term)
		} else {
			d.MinPayment = 1 + d.Balance/int64(10+random.IntN(200))
		}
		alone, err := Amortize(Loan{Balance: d.Balance, APRPercent: d.AprPercent, Payment: d.MinPayment, Term: d.Term, First: march, Later: d.Later})
		if err != nil {
			t.Fatal(err)
		}
		plan, ok, err := BuildPlanChecked([]Debt{d}, 0, Avalanche)
		if err != nil || ok != alone.Clears || ok && (plan.Months != len(alone.Rows) || plan.TotalInterest != alone.Interest || plan.TotalPaid != alone.Paid) {
			t.Fatalf("%+v: %d months with %d of interest, %v, %v; by itself %d with %d", d, plan.Months, plan.TotalInterest, ok, err, len(alone.Rows), alone.Interest)
		}
		sum, sumOK, err := PlanSummaryChecked([]Debt{d}, 0, Snowball)
		if err != nil || sumOK != ok || ok && (sum.Months != plan.Months || sum.TotalInterest != plan.TotalInterest) {
			t.Fatalf("%+v: the summary is %+v, %v, %v", d, sum, sumOK, err)
		}
	}
	// The extra goes to the rate that is highest at the time.
	debts := []Debt{{ID: "a", Balance: 1_000_000, AprPercent: 5, MinPayment: 10_000}, {ID: "b", Balance: 1_000_000, AprPercent: 3, MinPayment: 10_000, Later: []RateStep{{Payment: 3, APRPercent: 9}}}}
	months, err := Months(debts, 50_000, Avalanche, 3)
	if err != nil || months[0].Rows[1].Paid != 60_000 || months[1].Rows[1].Paid != 10_000 || months[0].Rows[2].Paid != 10_000 || months[1].Rows[2].Paid != 60_000 {
		t.Errorf("%+v, %v", months, err)
	}
}
