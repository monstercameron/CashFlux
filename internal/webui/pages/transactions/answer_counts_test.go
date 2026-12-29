// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// The number in "count toward" and "belong to" is of those that make up the amount, and entries
// that are left out or dated later are spoken of even when a split payment, a missing rate, or the
// other reason is spoken of first.
func TestTheAnswerCountsOnlyWhatMakesUpItsAmount(t *testing.T) {
	app := household(t)
	at := func(id, payee string, day time.Time, minor int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "checking", Date: day, Payee: payee, Desc: payee, Amount: usd(minor), CategoryID: "fun"}
	}
	split := at("split", "Costco", march(6), -100_00)
	split.CategoryID, split.Splits = "", []domain.CategorySplit{{CategoryID: "fun", Amount: usd(-60_00)}, {CategoryID: "food", Amount: usd(-40_00)}}
	left := at("left", "Kiosk", march(9), -15_00)
	left.CategoryID, left.ExcludeFromReports = "food", true
	kerneltest.Seed(t, app.Fixture, kernel.Categories, domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, split, left, at("zoo", "Zoo", march(10), -10_00), at("later", "Zoo", march(28), -20_00))
	kerneltest.Seed(t, app.Fixture, kernel.Budgets, domain.Budget{ID: "b", Name: "Fun", CategoryID: "fun", CategoryIDs: []string{"fun"},
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(100_00)})
	kerneltest.Seed(t, app.Fixture, kernel.Events, domain.Event{ID: "trip", Name: "Trip", Start: march(1), End: march(31)})
	for _, id := range []string{"split", "left", "zoo", "later"} {
		kerneltest.Seed(t, app.Fixture, kernel.TxnLinks, domain.EventLink("trip", id, march(9)))
	}
	for address, wants := range map[string][]string{
		"?budget=b": {
			"2 transactions count toward Fun, $70 in all.",
			"Of split payments, only the matching parts are counted.",
			"1 more is dated later and not counted yet.",
		},
		"?event=trip": {
			"2 transactions belong to Trip, $110 in all.",
			"1 more is listed but left out of your reports.",
			"1 more is dated later and not counted yet.",
		},
	} {
		s := real(t, app, "/transactions"+address)
		s.WaitFor("the answer", has(s, "in all."))
		s.Rest()
		text := s.Text()
		for _, want := range wants {
			if !strings.Contains(text, want) {
				at := strings.Index(text, " in all.")
				t.Errorf("%s: want %q, got %q", address, want, text[max(at-70, 0):min(at+180, len(text))])
			}
		}
	}
}
