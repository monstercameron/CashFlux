// SPDX-License-Identifier: MIT

package apphost_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// There is one score. Somebody is paid in francs without an exchange rate, so the payments of an average month are
// not known: Health has no score then, and Studio may not have one either. With another income in
// dollars both have the same, and both name the francs.
func TestHealthAndStudioHaveOneScoreWithoutARate(t *testing.T) {
	for name, dollars := range map[string]int64{"only francs": 0, "francs and dollars": 3_000_00} {
		e := newMC(t, mcDay(2026, time.December, 20), false)
		e.category("pay", "Pay", categories.Income)
		e.category("food", "Food", categories.Spending)
		e.account("bank", domain.TypeChecking, "USD", 30_000_00, "")
		e.account("chf", domain.TypeChecking, "CHF", 100_00, "")
		add := func(id string, day time.Time, account, code, category string, amount int64, in bool) {
			_, err := e.host.Transactions.Add(e.ctx, transactions.Draft{ID: id, AccountID: account, Day: day, Payee: id, CategoryID: category, Amount: mcAmt(amount, code), ComesIn: in})
			e.must(err)
		}
		for _, month := range []time.Month{time.September, time.October, time.November} {
			add("pay"+month.String(), mcDay(2026, month, 1), "chf", "CHF", "pay", 5_000_00, true)
			add("food"+month.String(), mcDay(2026, month, 3), "bank", "USD", "food", 2_000_00, false)
			if dollars > 0 {
				add("more"+month.String(), mcDay(2026, month, 2), "bank", "USD", "pay", dollars, true)
			}
		}
		page, err := e.host.Health.Page(e.ctx)
		e.must(err)
		studio, err := e.host.Studio.Check(e.ctx, "health_score")
		e.must(err)
		if (page.Score == nil) != (dollars == 0) || !slices.Equal(page.Missing, []string{"CHF"}) {
			t.Fatalf("%s: Health says %+v without %v", name, page.Score, page.Missing)
		}
		if (studio.Value == nil) != (page.Score == nil) || page.Score != nil && studio.Value.Hundredths != int64(page.Score.Points)*100 || !slices.Equal(studio.Missing, page.Missing) {
			t.Errorf("%s: Studio says %+v without %v; Health %+v without %v", name, studio.Value, studio.Missing, page.Score, page.Missing)
		}
	}
}
