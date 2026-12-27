// SPDX-License-Identifier: MIT

package health_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestTheChangeOfNetWorthMatchesTheProvedModel compares the change of net worth on the page with
// formal/lean/CashFlux/HealthWorth.lean, from the accounts and their entries.
func TestTheChangeOfNetWorthMatchesTheProvedModel(t *testing.T) {
	seen := map[health.Reason]int{}
	for i, line := range leanvectors.Lines(t, "health-worth.tsv") {
		cells := strings.Split(line, "\t")
		if len(cells) != 6 {
			t.Fatalf("line %d has %d columns", i+1, len(cells))
		}
		t.Run(fmt.Sprintf("line %d", i+1), func(t *testing.T) { seen[checkWorthLine(t, cells)]++ })
	}
	for _, reason := range []health.Reason{"", health.NoRate, health.NoStart, health.Below} {
		if seen[reason] < 2 {
			t.Errorf("only %d lines are about %q", seen[reason], reason)
		}
	}
}

func checkWorthLine(t *testing.T, cells []string) health.Reason {
	var accounts []domain.Account
	var rows []domain.Transaction
	for n, text := range strings.Split(cells[0], "|") {
		c := strings.Split(text, ":")
		v := modelNumbers(t, strings.Join(c[:4], ":"))
		code := "USD"
		if v[2] == 0 {
			code = "JPY"
		}
		account := domain.Account{ID: fmt.Sprint("account", n), Name: fmt.Sprint("Account ", n), Class: domain.ClassAsset, Type: domain.TypeSavings,
			Currency: code, OpeningBalance: money.New(v[3], code), ExcludeFromNetWorth: v[1] == 0}
		if v[0] > 0 {
			account.Class, account.Type = domain.ClassLiability, domain.TypeLoan
			account.LiabilitySign = []domain.LiabilitySign{domain.LiabilityPositiveOwed, domain.LiabilityNegativeOwed}[v[0]-1]
		}
		accounts = append(accounts, account)
		if c[4] == "-" {
			continue
		}
		for k, entry := range strings.Split(c[4], ";") {
			e := modelNumbers(t, strings.ReplaceAll(entry, "/", ":"))
			rows = append(rows, domain.Transaction{ID: fmt.Sprintf("%s-%d", account.ID, k), AccountID: account.ID, Desc: "Row",
				Date: on(3, 18).AddDate(0, 0, int(e[0])), Amount: money.New(e[1], code)})
		}
	}
	page := household(t, accounts, rows...).page(t)
	want := make([]int64, 5)
	for i, cell := range cells[1:] {
		want[i] = modelNumbers(t, cell)[0]
	}
	reason := []health.Reason{"", health.NoRate, health.NoStart, health.Below}[want[0]]
	if reason != "" {
		for _, other := range page.NotCounted {
			if other.Kind == health.WorthFactor && other.Reason != reason {
				t.Errorf("it does not count because %q, want %q", other.Reason, reason)
			}
		}
		if page.Worth != nil {
			t.Errorf("got %+v, want %q", page.Worth, reason)
		}
		return reason
	}
	got := page.Worth
	if got == nil {
		t.Fatalf("it does not count: %+v", page.NotCounted)
	}
	way, percent, short := health.Same, want[3], int64(0)
	switch {
	case percent > 0:
		way = health.Up
	case percent < 0:
		way, percent = health.Down, -percent
	}
	if got.Short != nil {
		short = got.Short.Amount
	}
	if got.Before.Amount != want[1] || got.Now.Amount != want[2] || got.Way != way || int64(got.Percent) != 10*percent || short != want[4] {
		t.Errorf("from %v to %v, %s by %d, %d short; want %v", got.Before, got.Now, got.Way, got.Percent, short, want)
	}
	return reason
}
