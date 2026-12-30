// SPDX-License-Identifier: MIT

package provisional_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/provisional"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// TestWhatABalanceKnewMatchesTheProvedModel compares the correction of a day with CashFlux.SaidKnown after its entries
// have changed. It is proved there that only what is typed later comes on top of the balance that was said, and that
// without the ids of the entries the day has the balance that the version before gave it.
func TestWhatABalanceKnewMatchesTheProvedModel(t *testing.T) {
	number := func(text string) int64 {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	seen := map[string]int{}
	for i, line := range leanvectors.Lines(t, "said-known.tsv") {
		f := strings.Split(line, "\t")
		if len(f) != 10 {
			t.Fatalf("line %d has %d fields", i+1, len(f))
		}
		account := domain.Account{ID: "a", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(number(f[1]), "USD")}
		if f[0] == "1" {
			account.Class, account.Type, account.LiabilitySign = domain.ClassLiability, domain.TypeCreditCard, domain.LiabilityPositiveOwed
		}
		rows := func(text string) (out []domain.Transaction) {
			for _, entry := range strings.Fields(text) {
				e := strings.Split(entry, ":")
				row := domain.Transaction{ID: "t" + e[0], AccountID: "a", Date: time.Date(2026, 9, int(number(e[1])), 0, 0, 0, 0, time.UTC), Amount: money.New(number(e[2]), "USD")}
				if e[3] == "1" {
					row.Source = domain.TxnSourceImported
				}
				out = append(out, row)
			}
			return out
		}
		before, after := rows(f[4]), rows(f[5])
		said, err := provisional.Said(account, before, time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC), true)
		if err != nil {
			t.Fatal(err)
		}
		said.Minor = number(f[2])
		if lost := f[3] == "1"; lost {
			said.KnownTxnIDs = nil
		}
		account.SaidBalances = []domain.SaidBalance{said}
		for _, was := range before {
			if at := slices.IndexFunc(after, func(t domain.Transaction) bool { return t.ID == was.ID }); at >= 0 {
				account.SaidBalances = provisional.Moved(account, was, after[at])
			}
		}
		said = account.SaidBalances[0]
		changes, err := provisional.Hold(account, account.SaidBalances, after)
		if err != nil {
			t.Fatal(err)
		}
		correction := int64(0)
		if len(changes) == 1 {
			correction = changes[0].After.Amount.Amount
		}
		if got, want := fmt.Sprint(*said.Entered, len(said.KnownTxnIDs), correction), fmt.Sprint(number(f[6]), number(f[7]), number(f[9])); got != want {
			t.Errorf("line %d: entered, known and the correction are %s, proved %s", i+1, got, want)
		}
		holds, err := ledger.BalanceThrough(account, provisional.Kept(after, changes), said.Day)
		if err != nil {
			t.Fatal(err)
		}
		on, top := reconcile.Stated(holds.Amount-number(f[8]), reconcile.ConventionFor(account)), number(f[8])
		if on != number(f[2]) {
			t.Errorf("line %d: the day has %d besides the %d on top, and %s was said", i+1, on, top, f[2])
		}
		seen[fmt.Sprintf("lost %s, on top %v", f[3], top != 0)]++
	}
	if len(seen) != 4 || slices.ContainsFunc([]string{"lost 0, on top true", "lost 1, on top true"}, func(what string) bool { return seen[what] < 40 }) {
		t.Errorf("the lines have %v", seen)
	}
}
