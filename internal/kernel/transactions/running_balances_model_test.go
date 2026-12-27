// SPDX-License-Identifier: MIT

package transactions_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

func runBalDay(offset int) time.Time {
	return time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, offset)
}

func parseRunInt64(t *testing.T, s string) int64 {
	t.Helper()
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt64(%q): %v", s, err)
	}
	return v
}

func checkRunningBalanceVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	opening := parseRunInt64(t, f[1])
	d1, _ := strconv.Atoi(f[4])
	a1 := parseRunInt64(t, f[5])
	d2, _ := strconv.Atoi(f[7])
	a2 := parseRunInt64(t, f[8])
	d3, _ := strconv.Atoi(f[10])
	a3 := parseRunInt64(t, f[11])
	wantRun := strings.Split(f[15], ",")
	if len(wantRun) != 3 {
		t.Fatalf("line %d: want 3 running balances, got %q", lineNo, f[15])
	}

	fx := kerneltest.New(t)
	api := transactions.New(fx.Kernel)
	kerneltest.Seed(t, fx, kernel.Accounts,
		domain.Account{ID: "a1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(opening, "USD")},
		domain.Account{ID: "a2", Name: "Other", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
	)
	kerneltest.Seed(t, fx, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "a1", Date: runBalDay(d1), Payee: "P1", Amount: money.New(a1, "USD"), Reviewed: true},
		domain.Transaction{ID: "tOther", AccountID: "a2", Date: runBalDay(d1), Payee: "Other", Amount: money.New(999999, "USD"), Reviewed: true},
		domain.Transaction{ID: "t2", AccountID: "a1", Date: runBalDay(d2), Payee: "P2", Amount: money.New(a2, "USD"), Reviewed: true},
		domain.Transaction{ID: "t3", AccountID: "a1", Date: runBalDay(d3), Payee: "P3", Amount: money.New(a3, "USD"), Reviewed: true},
	)
	page, err := api.Page(t.Context(), transactions.View{
		AccountIDs: []string{"a1"},
		Time:       transactions.Time{Kind: transactions.AllDays},
		By:         transactions.ByDay,
	})
	if err != nil {
		t.Fatalf("line %d: Page err = %v", lineNo, err)
	}
	if !page.Balances {
		t.Fatalf("line %d: Page.Balances = false, want true", lineNo)
	}
	got := map[string]int64{}
	for _, g := range page.Groups {
		for _, row := range g.Rows {
			if row.Balance == nil {
				t.Fatalf("line %d: row %s missing Balance", lineNo, row.ID)
			}
			got[row.ID] = row.Balance.Amount
		}
	}
	for i, id := range []string{"t1", "t2", "t3"} {
		want := parseRunInt64(t, wantRun[i])
		if got[id] != want {
			t.Fatalf("line %d: balance after %s = %d, want %d", lineNo, id, got[id], want)
		}
	}
}

// TestRunningBalancesMatchTheProvedModel verifies live (*books).balances in
// internal/kernel/transactions/answer.go through transactions.API.Page against
// formal/lean/vectors/ledger-core.tsv (CashFlux.LedgerCore.runningBalances).
func TestRunningBalancesMatchTheProvedModel(t *testing.T) {
	checked := 0
	for idx, line := range leanvectors.Lines(t, "ledger-core.tsv") {
		fields := strings.Split(line, "\t")
		if fields[0] != "0" {
			continue
		}
		checked++
		checkRunningBalanceVector(t, idx+1, fields)
	}
	if checked < 100 {
		t.Fatalf("too few running balance vectors checked: %d", checked)
	}
}
