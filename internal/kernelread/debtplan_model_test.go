// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestPaidAheadMatchesTheProvedModel compares Debts.PlannedDebts against the proved paidAhead
// definition in formal/lean/CashFlux/Debt.lean via formal/lean/vectors/debt-paid-ahead.tsv.
func TestPaidAheadMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "debt-paid-ahead.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 200 {
		t.Fatalf("debt-paid-ahead.tsv has only %d lines, want >= 200", len(lines))
	}
	apr, yes := 6.0, true
	for i, line := range lines {
		parts := strings.Split(strings.TrimSpace(line), "\t")
		if len(parts) != 5 {
			t.Fatalf("debt-paid-ahead.tsv line %d has %d fields, want 5", i+1, len(parts))
		}
		v := make([]int64, 5)
		for j, s := range parts {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				t.Fatalf("line %d col %d (%q): %v", i+1, j+1, s, err)
			}
			v[j] = n
		}
		payment, includes, found, done, want := v[0], v[1], v[2], v[3] == 1, v[4]
		least := payment + includes
		balance := least*12 + found + 1000_00

		loan := domain.Account{
			ID:              "loan",
			Name:            "Loan",
			Class:           domain.ClassLiability,
			Type:            domain.TypeMortgage,
			Currency:        "USD",
			OpeningBalance:  money.New(-balance, "USD"),
			InterestRateAPR: &apr,
			MinPayment:      money.New(least, "USD"),
			DueDayOfMonth:   25,
			IncludeInPayoff: &yes,
		}
		if includes > 0 {
			inc := money.New(includes, "USD")
			loan.PaymentIncludes = &inc
		}
		chk := domain.Account{
			ID:             "chk",
			Name:           "Checking",
			Class:          domain.ClassAsset,
			Type:           domain.TypeChecking,
			Currency:       "USD",
			OpeningBalance: money.New(balance, "USD"),
		}
		f := debtHousehold(t, loan, chk)
		if found > 0 {
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "p-out", AccountID: "chk", Date: june(18), Amount: money.New(-found, "USD"), TransferAccountID: "loan", TransferGroupID: "p"},
				domain.Transaction{ID: "p-in", AccountID: "loan", Date: june(18), Amount: money.New(found, "USD"), TransferAccountID: "chk", TransferGroupID: "p"})
		}
		if done && found < least {
			paidMap, err := json.Marshal(map[string]int64{domain.OccurrenceKey("loan", june(25)): least})
			if err != nil {
				t.Fatal(err)
			}
			f.Store.Write(t, "appkv", bills.PaidKey, string(paidMap))
		}
		if !done && found >= least {
			kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
				ID:        "auto",
				Label:     "Loan payment",
				AccountID: "chk",
				Amount:    money.New(-least, "USD"),
				Cadence:   domain.CadenceMonthly,
				NextDue:   june(25),
				Autopost:  true,
			})
		}

		debts := readDebts(t, f)
		planned, err := debts.PlannedDebts()
		if err != nil {
			t.Fatalf("line %d: PlannedDebts: %v", i+1, err)
		}
		if len(planned) != 1 || planned[0].Outside != kernelread.InPlan {
			t.Fatalf("line %d: got %+v, want 1 debt in plan", i+1, planned)
		}
		if planned[0].Ahead != want {
			t.Errorf("line %d (payment=%d includes=%d found=%d done=%v): PlannedDebts Ahead = %d, want %d",
				i+1, payment, includes, found, done, planned[0].Ahead, want)
		}
	}
}
