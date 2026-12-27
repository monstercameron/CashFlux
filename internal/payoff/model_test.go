// SPDX-License-Identifier: MIT

package payoff

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// vectors calls check with the numbers of each line of a file written by formal/lean/generate. The
// definitions behind them are the ones whose properties are proved. Rates are in hundredths of a
// percent.
func vectors(t *testing.T, name string, fields int, check func(v []int64)) {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", name))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("%s has only %d lines", name, len(lines))
	}
	for i, line := range lines {
		parts := strings.Split(strings.TrimSpace(line), "\t")
		if len(parts) != fields {
			t.Fatalf("%s line %d has %d fields, want %d", name, i+1, len(parts), fields)
		}
		v := make([]int64, fields)
		for j, part := range parts {
			if v[j], err = strconv.ParseInt(part, 10, 64); err != nil {
				t.Fatal(err)
			}
		}
		check(v)
	}
}

// compare checks a schedule with the months, interest, payments and last payment of the model.
func compare(t *testing.T, loan Loan, want []int64) Schedule {
	t.Helper()
	got, err := Amortize(loan)
	if err != nil {
		t.Fatalf("%+v: %v", loan, err)
	}
	if want[0] == 0 {
		if got.Clears {
			t.Errorf("%+v ends after %d months; the model says never", loan, len(got.Rows))
		}
		return got
	}
	last := AmortRow{}
	if len(got.Rows) > 0 {
		last = got.Rows[len(got.Rows)-1]
	}
	if !got.Clears || int64(len(got.Rows)) != want[0] || got.Interest != want[1] || got.Paid != want[2] || last.PaymentMinor != want[3] {
		t.Errorf("%+v: %d months, interest %d, paid %d, last payment %d; the model says %v",
			loan, len(got.Rows), got.Interest, got.Paid, last.PaymentMinor, want)
	}
	balance := loan.Balance
	for _, row := range got.Rows {
		balance -= row.PrincipalMinor
		if row.PaymentMinor != row.PrincipalMinor+row.InterestMinor || row.BalanceMinor != balance || balance < 0 {
			t.Fatalf("%+v: row %+v does not add up", loan, row)
		}
	}
	return got
}

func TestLoansWithATermMatchTheProvedModel(t *testing.T) {
	vectors(t, "amortize-term.tsv", 9, func(v []int64) {
		loan := Loan{Balance: v[0], APRPercent: float64(v[1]) / 100, Term: int(v[2]), Extra: v[3]}
		if got := compare(t, loan, v[5:]); got.Payment != v[4] {
			t.Errorf("%+v: level payment %d, the model says %d", loan, got.Payment, v[4])
		}
	})
}

func TestFixedPaymentsMatchTheProvedModel(t *testing.T) {
	vectors(t, "amortize-payment.tsv", 7, func(v []int64) {
		compare(t, Loan{Balance: v[0], APRPercent: float64(v[1]) / 100, Payment: v[2]}, v[3:])
	})
}

func TestPlansMatchTheProvedModel(t *testing.T) {
	vectors(t, "payoff-plan.tsv", 20, func(v []int64) {
		strategy := Snowball
		if v[0] == 1 {
			strategy = Avalanche
		}
		var debts []Debt
		var months []int64
		var owed int64
		for i := range 4 {
			in := v[2+3*i:]
			debts = append(debts, Debt{ID: strconv.Itoa(i), Name: "Card", Balance: in[0], AprPercent: float64(in[1]) / 100, MinPayment: in[2]})
			if owed += in[0]; in[0] > 0 {
				months = append(months, v[16+i])
			}
		}
		plan, ok, err := BuildPlanChecked(debts, v[1], strategy)
		if err != nil || ok != (v[14] > 0) || int64(plan.Months) != v[14] || plan.TotalInterest != v[15] {
			t.Errorf("%v: %d months, interest %d, ends %v, %v; the model says %d, %d", v[:14], plan.Months, plan.TotalInterest, ok, err, v[14], v[15])
			return
		}
		if clears, cErr := ClearsChecked(debts, v[1], strategy); cErr != nil || clears != ok {
			t.Errorf("%v: ClearsChecked=(%v,%v), want (%v,nil)", v[:14], clears, cErr, ok)
		}
		if sum, sOk, sErr := PlanSummaryChecked(debts, v[1], strategy); sErr != nil || sOk != ok || sum.Months != plan.Months || sum.TotalInterest != plan.TotalInterest || sum.TotalPaid != plan.TotalPaid {
			t.Errorf("%v: PlanSummaryChecked=(%+v,%v,%v), want (%d,%d,%d,%v,nil)", v[:14], sum, sOk, sErr, plan.Months, plan.TotalInterest, plan.TotalPaid, ok)
		} else if ok {
			for i, d := range plan.Debts {
				if sum.DebtMonths[i] != d.Month {
					t.Errorf("%v: debt %d summary month %d != plan %d", v[:14], i, sum.DebtMonths[i], d.Month)
				}
			}
		}
		if !ok {
			return
		}
		var interest, paid int64
		for i, d := range plan.Debts {
			interest += d.Interest
			paid += d.Paid
			if int64(d.Month) != months[i] {
				t.Errorf("%v: debt %s ends in month %d, the model says %d", v[:14], d.ID, d.Month, months[i])
			}
		}
		if interest != plan.TotalInterest || paid != plan.TotalPaid || paid != owed+interest {
			t.Errorf("%v: the debts cost %d interest and %d in all, the plan %d and %d", v[:14], interest, paid, plan.TotalInterest, plan.TotalPaid)
		}
	})
}
