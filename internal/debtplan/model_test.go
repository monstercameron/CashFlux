// SPDX-License-Identifier: MIT

package debtplan_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/debtplan"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

func loadDebtPlanVectors(t *testing.T) [][]int64 {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "debt-plan.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("debt-plan.tsv has only %d lines, want >= 1000", len(lines))
	}
	rows := make([][]int64, len(lines))
	for i, line := range lines {
		parts := strings.Split(strings.TrimSpace(line), "\t")
		if len(parts) != 30 {
			t.Fatalf("debt-plan.tsv line %d has %d fields, want 30", i+1, len(parts))
		}
		v := make([]int64, 30)
		for j, p := range parts {
			n, err := strconv.ParseInt(p, 10, 64)
			if err != nil {
				t.Fatalf("debt-plan.tsv line %d field %d (%q): %v", i+1, j+1, p, err)
			}
			v[j] = n
		}
		rows[i] = v
	}
	return rows
}

func makeAccount(id, code string, counts, posOwed bool, opening, minRaw, rateBps int64) domain.Account {
	sign := domain.LiabilityNegativeOwed
	if posOwed {
		sign = domain.LiabilityPositiveOwed
	}
	return domain.Account{
		ID:                  id,
		Name:                id,
		Type:                domain.TypeCreditCard,
		Class:               domain.ClassLiability,
		LiabilitySign:       sign,
		ExcludeFromNetWorth: !counts,
		Currency:            code,
		OpeningBalance:      money.New(opening, code),
		MinPayment:          money.New(minRaw, code),
	}.WithRateAPR(float64(rateBps) / 100)
}

func assertScheduleInvariants(t *testing.T, line int, label string, pdebts []payoff.Debt, extra int64, plan payoff.Plan) {
	t.Helper()
	var startOwed, budget int64
	budget = extra
	for _, d := range pdebts {
		startOwed += d.Balance
		budget += d.MinPayment
	}
	var sumInterest, sumPaid int64
	monthPaid := make([]int64, plan.Months)
	for i, d := range plan.Debts {
		sumInterest += d.Interest
		sumPaid += d.Paid
		bal := pdebts[i].Balance
		for m, row := range d.Rows {
			if row.Left < 0 || row.Paid > bal+row.Interest || row.Left != bal+row.Interest-row.Paid {
				t.Fatalf("line %d (%s): debt %s month %d breaks single-step conservation: prev=%d row=%+v",
					line, label, d.ID, m+1, bal, row)
			}
			bal = row.Left
			monthPaid[m] += row.Paid
		}
		if bal != 0 {
			t.Fatalf("line %d (%s): cleared debt %s ended with balance %d", line, label, d.ID, bal)
		}
	}
	if sumInterest != plan.TotalInterest || sumPaid != plan.TotalPaid {
		t.Fatalf("line %d (%s): debt totals (%d, %d) != plan totals (%d, %d)",
			line, label, sumInterest, sumPaid, plan.TotalInterest, plan.TotalPaid)
	}
	if plan.TotalPaid != startOwed+plan.TotalInterest {
		t.Fatalf("line %d (%s): TotalPaid %d != startOwed %d + TotalInterest %d",
			line, label, plan.TotalPaid, startOwed, plan.TotalInterest)
	}
	for m, paid := range monthPaid {
		if paid > budget {
			t.Fatalf("line %d (%s): month %d paid %d exceeds budget %d", line, label, m+1, paid, budget)
		}
		if m < plan.Months-1 && paid != budget {
			t.Fatalf("line %d (%s): non-final month %d paid %d != budget %d (rollover gap)",
				line, label, m+1, paid, budget)
		}
	}
}

func TestDebtPlanMatchesProvedModel(t *testing.T) {
	rows := loadDebtPlanVectors(t)
	for i, v := range rows {
		line := i + 1
		rateTable := map[string]money.Rate{}
		cur0 := "USD"
		if v[5] != v[6] {
			cur0 = "EUR"
			r, err := money.NewRate(v[5], v[6])
			if err != nil {
				t.Fatalf("line %d fx0: %v", line, err)
			}
			rateTable[cur0] = r
		}
		cur1 := "USD"
		if v[13] != v[14] {
			cur1 = "CAD"
			r, err := money.NewRate(v[13], v[14])
			if err != nil {
				t.Fatalf("line %d fx1: %v", line, err)
			}
			rateTable[cur1] = r
		}
		rates := currency.Rates{Base: "USD", Rates: rateTable}
		acct0 := makeAccount("d0", cur0, v[0] == 1, v[1] == 1, v[2], v[4], v[7])
		acct1 := makeAccount("d1", cur1, v[8] == 1, v[9] == 1, v[10], v[12], v[15])
		txns := []domain.Transaction{
			{ID: "t0", AccountID: "d0", Amount: money.New(v[3], cur0)},
			{ID: "t1", AccountID: "d1", Amount: money.New(v[11], cur1)},
		}

		debts, from, missing := debtplan.Owed([]domain.Account{acct0, acct1}, txns, rates)
		if len(missing) != 0 {
			t.Fatalf("line %d: unexpected missing = %q", line, missing)
		}
		if len(debts) != len(from) {
			t.Fatalf("line %d: len(debts)=%d != len(from)=%d", line, len(debts), len(from))
		}

		var wantDebts []debtplan.Debt
		if v[18] > 0 {
			wantDebts = append(wantDebts, debtplan.Debt{
				ID: "d0", Name: "d0", BalanceMinor: v[18],
				APRPct: float64(v[7]) / 100, MinPaymentMinor: v[19],
			})
		}
		if v[20] > 0 {
			wantDebts = append(wantDebts, debtplan.Debt{
				ID: "d1", Name: "d1", BalanceMinor: v[20],
				APRPct: float64(v[15]) / 100, MinPaymentMinor: v[21],
			})
		}
		if len(debts) != len(wantDebts) {
			t.Fatalf("line %d: got %d debts (%+v), model says %d (%+v)",
				line, len(debts), debts, len(wantDebts), wantDebts)
		}
		for k := range debts {
			if debts[k] != wantDebts[k] {
				t.Fatalf("line %d debt %d: got %+v, model says %+v", line, k, debts[k], wantDebts[k])
			}
			if from[k].ID != debts[k].ID {
				t.Fatalf("line %d from[%d].ID = %q, want %q", line, k, from[k].ID, debts[k].ID)
			}
		}

		pdebts := make([]payoff.Debt, len(debts))
		for k, d := range debts {
			pdebts[k] = payoff.Debt{
				ID: d.ID, Name: d.Name, Balance: d.BalanceMinor,
				AprPercent: d.APRPct, MinPayment: d.MinPaymentMinor,
			}
		}

		extra1, extra2 := v[16], v[17]
		plan1, ok1, err1 := payoff.BuildPlanChecked(pdebts, extra1, payoff.Avalanche)
		plan2, ok2, err2 := payoff.BuildPlanChecked(pdebts, extra2, payoff.Avalanche)
		if err1 != nil || err2 != nil {
			t.Fatalf("line %d: unexpected payoff errors err1=%v err2=%v", line, err1, err2)
		}
		if ok1 != (v[22] == 1) || ok2 != (v[26] == 1) {
			t.Fatalf("line %d: clears=(%v,%v), model says (%d,%d)", line, ok1, ok2, v[22], v[26])
		}
		if ok1 {
			if int64(plan1.Months) != v[23] || plan1.TotalInterest != v[24] || plan1.TotalPaid != v[25] {
				t.Fatalf("line %d extra1=%d: got (%d, %d, %d), model says (%d, %d, %d)",
					line, extra1, plan1.Months, plan1.TotalInterest, plan1.TotalPaid, v[23], v[24], v[25])
			}
			assertScheduleInvariants(t, line, "extra1", pdebts, extra1, plan1)
		}
		if ok2 {
			if int64(plan2.Months) != v[27] || plan2.TotalInterest != v[28] || plan2.TotalPaid != v[29] {
				t.Fatalf("line %d extra2=%d: got (%d, %d, %d), model says (%d, %d, %d)",
					line, extra2, plan2.Months, plan2.TotalInterest, plan2.TotalPaid, v[27], v[28], v[29])
			}
			assertScheduleInvariants(t, line, "extra2", pdebts, extra2, plan2)
		}
		if ok1 {
			if !ok2 || plan2.Months > plan1.Months || plan2.TotalInterest > plan1.TotalInterest || plan2.TotalPaid > plan1.TotalPaid {
				t.Fatalf("line %d: monotonicity violated for extra1=%d <= extra2=%d: plan1=(%d,%d,%d) plan2=(ok=%v,%d,%d,%d)",
					line, extra1, extra2, plan1.Months, plan1.TotalInterest, plan1.TotalPaid,
					ok2, plan2.Months, plan2.TotalInterest, plan2.TotalPaid)
			}
		}
	}
}

func TestDebtPlanSignFlipInvariance(t *testing.T) {
	rateEUR, err := money.NewRate(1085, 1000)
	if err != nil {
		t.Fatal(err)
	}
	rates := currency.Rates{Base: "USD", Rates: map[string]money.Rate{"EUR": rateEUR}}
	for _, bal := range []int64{-250_000, -1, 0, 1, 50_000} {
		neg := makeAccount("a", "EUR", true, false, bal, 5_000, 1999)
		pos := makeAccount("a", "EUR", true, true, -bal, 5_000, 1999)
		dNeg, _, mNeg := debtplan.Owed([]domain.Account{neg}, nil, rates)
		dPos, _, mPos := debtplan.Owed([]domain.Account{pos}, nil, rates)
		if len(mNeg) != 0 || len(mPos) != 0 {
			t.Fatalf("bal=%d: unexpected missing (%q, %q)", bal, mNeg, mPos)
		}
		if len(dNeg) != len(dPos) || (len(dNeg) == 1 && dNeg[0] != dPos[0]) {
			t.Fatalf("bal=%d: sign flip mismatch: neg=%+v pos=%+v", bal, dNeg, dPos)
		}
	}
}
