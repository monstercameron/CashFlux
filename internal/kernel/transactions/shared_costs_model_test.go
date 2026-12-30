// SPDX-License-Identifier: MIT

package transactions_test

import (
	"slices"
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

func parseCSVNats(t *testing.T, s string) []int64 {
	t.Helper()
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]int64, len(parts))
	for i, p := range parts {
		v, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			t.Fatalf("parseInt64(%q): %v", p, err)
		}
		out[i] = v
	}
	return out
}

func checkTxDivideVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	if len(f) != 8 {
		t.Fatalf("line %d: tx row has %d fields, want 8", lineNo, len(f))
	}
	cur := f[1]
	sign, _ := strconv.ParseInt(f[2], 10, 64)
	whole, _ := strconv.ParseInt(f[3], 10, 64)
	wantAmts := parseCSVNats(t, f[5])
	wantRest, _ := strconv.ParseInt(f[6], 10, 64)
	wantOver, _ := strconv.ParseInt(f[7], 10, 64)

	fx := kerneltest.New(t)
	api := transactions.New(fx.Kernel)
	kerneltest.Seed(t, fx, kernel.Accounts, domain.Account{
		ID: "a1", Name: "Main", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: cur,
	})
	kerneltest.Seed(t, fx, kernel.Transactions, domain.Transaction{
		ID: "tx1", AccountID: "a1", Date: time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC),
		Payee: "Shop", Amount: money.New(sign*whole, cur), Reviewed: true,
	})
	var lines []transactions.SplitLine
	for i, raw := range strings.Split(f[4], ",") {
		ln := transactions.SplitLine{ID: strconv.Itoa(i)}
		if raw != "N" {
			v, err := strconv.Atoi(raw)
			if err != nil {
				t.Fatalf("line %d: share %q: %v", lineNo, raw, err)
			}
			ln.Share = &v
		}
		lines = append(lines, ln)
	}
	got, err := api.CheckSplit(t.Context(), transactions.Split{
		Ref: transactions.Ref{ID: "tx1"}, ByShare: true, Lines: lines,
	})
	if err != nil {
		t.Fatalf("line %d: CheckSplit err = %v", lineNo, err)
	}
	gotAmts := make([]int64, len(got.Amounts))
	for i, a := range got.Amounts {
		if a.Currency != cur {
			t.Fatalf("line %d: part %d currency = %q, want %q", lineNo, i, a.Currency, cur)
		}
		gotAmts[i] = a.Amount
	}
	if !slices.Equal(gotAmts, wantAmts) || got.Rest.Amount != wantRest || got.Over.Amount != wantOver {
		t.Fatalf("line %d: CheckSplit = (amounts=%v, rest=%d, over=%d), want (%v, %d, %d)",
			lineNo, gotAmts, got.Rest.Amount, got.Over.Amount, wantAmts, wantRest, wantOver)
	}
}

// TestDivideMatchesTheProvedModel verifies live divide and checkSplit in
// internal/kernel/transactions/split.go via transactions.API.CheckSplit against
// formal/lean/vectors/shared-costs-splits.tsv (CashFlux.SharedCosts).
func TestDivideMatchesTheProvedModel(t *testing.T) {
	checked := 0
	for idx, line := range leanvectors.Lines(t, "shared-costs-splits.tsv") {
		f := strings.Split(line, "\t")
		if f[0] != "tx" {
			continue
		}
		checked++
		checkTxDivideVector(t, idx+1, f)
	}
	if checked < 70 {
		t.Fatalf("too few tx split vectors checked: %d", checked)
	}
}
