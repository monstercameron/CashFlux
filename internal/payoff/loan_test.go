// SPDX-License-Identifier: MIT

package payoff

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestLevelPaymentMatchesPublishedLoan(t *testing.T) {
	// The sample Closing Disclosure of the Consumer Financial Protection Bureau, form H-25(B):
	// $162,000 at 3.875% over 30 years has a monthly principal and interest of $761.78.
	got, err := LevelPayment(16_200_000, 3.875, 360)
	if err != nil || got != 76_178 {
		t.Errorf("payment = %d, %v; want 76178", got, err)
	}
}

func TestPaymentsStayOnTheirDay(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	cases := []struct {
		loan Loan
		want []time.Time
	}{
		{Loan{First: day(time.January, 31)}, []time.Time{day(1, 31), day(2, 28), day(3, 31), day(4, 30)}},
		{Loan{First: day(time.February, 28), DueDay: 31}, []time.Time{day(2, 28), day(3, 31), day(4, 30), day(5, 31)}},
		{Loan{First: day(time.March, 15)}, []time.Time{day(3, 15), day(4, 15), day(5, 15), day(6, 15)}},
	}
	for _, c := range cases {
		c.loan.Balance, c.loan.Term = 40000, 4
		got, err := Amortize(c.loan)
		if err != nil || len(got.Rows) != 4 {
			t.Fatalf("%+v: %d rows, %v", c.loan, len(got.Rows), err)
		}
		for i, row := range got.Rows {
			if !row.Date.Equal(c.want[i]) {
				t.Errorf("first %s: payment %d is on %s, want %s", c.loan.First.Format("Jan 2"), i+1, row.Date.Format("Jan 2"), c.want[i].Format("Jan 2"))
			}
		}
	}
	schedule, err := Amortize(Loan{Balance: 30000, Payment: 10000, First: day(time.February, 28), DueDay: 31})
	if err != nil {
		t.Fatal(err)
	}
	rows := schedule.Rows
	if len(rows) != 3 || !rows[0].Date.Equal(day(2, 28)) || !rows[1].Date.Equal(day(3, 31)) {
		t.Errorf("a fixed payment on every 31st is on %v", rows)
	}
}

func TestSmallLoansGoDownFromTheFirstPayment(t *testing.T) {
	// 100 units at 30% cost 2.5 a month, which rounds to 3. The level payment rounds to 3 too, so
	// without a unit more the whole 100 would stay owed until the last of 360 payments.
	got, err := Amortize(Loan{Balance: 100, APRPercent: 30, Term: 360})
	if err != nil || !got.Clears || got.Payment != 4 || got.Rows[0].BalanceMinor != 99 || len(got.Rows) > 60 {
		t.Errorf("payment %d, %d payments, clears %v, %v", got.Payment, len(got.Rows), got.Clears, err)
	}
}

func TestExtraNeverMakesALoanLonger(t *testing.T) {
	// The rounded payment leaves a little for the last month. One cent more must not add a month.
	for _, term := range []int{12, 60, 360} {
		plain, _ := Amortize(Loan{Balance: 10_000_000, APRPercent: 6, Term: term})
		extra, _ := Amortize(Loan{Balance: 10_000_000, APRPercent: 6, Term: term, Extra: 1})
		if len(extra.Rows) > len(plain.Rows) || extra.Interest > plain.Interest {
			t.Errorf("%d months: a cent more takes %d months and %d interest, without it %d and %d",
				term, len(extra.Rows), extra.Interest, len(plain.Rows), plain.Interest)
		}
	}
}

func TestWhatCannotBeWorkedOutIsAnError(t *testing.T) {
	if _, err := Amortize(Loan{Balance: 100, APRPercent: math.NaN(), Payment: 10}); !errors.Is(err, money.ErrInvalidRate) {
		t.Errorf("a rate that is no number: %v", err)
	}
	if _, err := Amortize(Loan{Balance: math.MaxInt64, APRPercent: 5000, Payment: 10}); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("interest that does not fit: %v", err)
	}
	out, err := Amortize(Loan{Balance: 100_000, APRPercent: 24, Payment: 2000})
	if err != nil || out.Clears || len(out.Rows) != 0 {
		t.Errorf("a payment of exactly the interest gives %d rows, clears %v, %v", len(out.Rows), out.Clears, err)
	}
	for _, tc := range []Loan{
		{Balance: 10000_00, APRPercent: 36, Payment: 100_00},
		{Balance: 50000_00, APRPercent: 29.99, Payment: 500_00},
	} {
		if sched, err := Amortize(tc); err != nil || sched.Clears || len(sched.Rows) != 0 {
			t.Errorf("%+v: clears=%v rows=%d err=%v, want never", tc, sched.Clears, len(sched.Rows), err)
		}
		if _, ok := BuildPlan([]Debt{{Balance: tc.Balance, AprPercent: tc.APRPercent, MinPayment: tc.Payment}}, 0, Avalanche); ok {
			t.Errorf("%+v: BuildPlan reported viable, want not viable", tc)
		}
	}
}

func TestAPlanMayStartWithTheTotalGoingUp(t *testing.T) {
	// $1,000 at 24% and $50,000 at 6% cost $270 a month against a budget of $260. Once the card
	// is gone, $260 is more than the interest on the loan, so the plan does end.
	debts := []Debt{{ID: "card", Balance: 1000_00, AprPercent: 24}, {ID: "loan", Balance: 50_000_00, AprPercent: 6}}
	plan, ok := BuildPlan(debts, 260_00, Avalanche)
	if !ok {
		t.Fatal("the plan was called impossible")
	}
	if plan.Schedule[0] <= 51_000_00 || plan.Schedule[plan.Months-1] != 0 || plan.Debts[0].Month != 5 {
		t.Errorf("first total %d, last %d, the card ends in month %d", plan.Schedule[0], plan.Schedule[plan.Months-1], plan.Debts[0].Month)
	}
	// Paying the small balance first is the same order here, so both strategies agree.
	if snow, ok := BuildPlan(debts, 260_00, Snowball); !ok || snow.Months != plan.Months {
		t.Errorf("snowball takes %d months (%v), avalanche %d", snow.Months, ok, plan.Months)
	}
}

func TestPlansFollowTheOrderTheyShow(t *testing.T) {
	// Equal rates: the ladder names the small balance first, so the plan has to pay it first.
	debts := []Debt{{Name: "Big", Balance: 100000, AprPercent: 20}, {Name: "Small", Balance: 50000, AprPercent: 20}}
	plan, ok := BuildPlan(debts, 10000, Avalanche)
	if order := FocusOrder(debts, Avalanche); !ok || order[0] != "Small" || plan.Order[0] != order[0] {
		t.Errorf("the ladder starts with %s, the plan clears %v first", FocusOrder(debts, Avalanche)[0], plan.Order)
	}
	// Two cards with one name are still two debts.
	twins := []Debt{{ID: "a", Name: "Visa", Balance: 100000, AprPercent: 10}, {ID: "b", Name: "Visa", Balance: 50000, AprPercent: 20}}
	if order := Focus(twins, Avalanche); order[0].ID != "b" || order[1].ID != "a" {
		t.Errorf("order = %+v", order)
	}
}
