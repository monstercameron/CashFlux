// SPDX-License-Identifier: MIT

package dues_test

import (
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestAccountForecastStartsWithTheBalance proves that the balances a book adds up once are those of each
// account on its own: with entries for a later day, in another currency, archived, and with one account
// whose balance is too large to work out, which must not take the others with it.
func TestAccountForecastStartsWithTheBalance(t *testing.T) {
	f := home(t)
	f.Broken("one balance is too large to work out", integrity.CheckBalance)
	old, eur := account("old", domain.TypeChecking, usd(700)), account("eur", domain.TypeSavings, money.New(5000, "EUR"))
	old.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts, old, eur, account("huge", domain.TypeSavings, usd(math.MaxInt64-5)))
	kerneltest.Seed(t, f, kernel.Transactions,
		spend("a", "chk", day(3, 1), usd(-1234)), spend("b", "chk", day(3, 18), usd(99)), spend("later", "chk", day(3, 25), usd(-500)),
		spend("c", "eur", day(2, 2), money.New(-400, "EUR")), spend("d", "eur", day(3, 28), money.New(-1, "EUR")),
		spend("e", "old", day(2, 2), usd(-70)), spend("f", "old", day(3, 20), usd(-3)),
		spend("g", "huge", day(3, 2), usd(math.MaxInt64/2)), spend("h", "huge", day(3, 28), usd(-1)),
		spend("i", "card", day(3, 3), usd(-8000)), spend("j", "card", day(3, 27), usd(-1)))
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
		b, err := dues.Read(r, f.Kernel.Now())
		if err != nil {
			return 0, err
		}
		for _, a := range b.Accounts {
			balance, wrong := ledger.BalanceThrough(a, b.Transactions, b.Today)
			got, known, err := b.AccountForecast(a.ID, day(4, 10))
			if err != nil {
				return 0, err
			}
			if wrong != nil {
				if known || a.ID != "huge" {
					t.Errorf("%s has a forecast %v although its balance is unknown: %v", a.ID, known, wrong)
				}
				continue
			}
			if start, err := got.Start.Amount.Sub(got.Overdrawn.Amount); err != nil || start.Amount != balance.Amount || start.Currency != a.Currency {
				t.Errorf("%s starts with %v (%v), want %v", a.ID, start, err, balance)
			}
			if known != (a.ID != "sav" && a.ID != "own") {
				t.Errorf("%s: known %v", a.ID, known)
			}
		}
		if _, err := b.Forecast(day(4, 10)); err == nil {
			t.Error("a forecast of the household hides an account that cannot be worked out")
		}
		return 0, nil
	}); err != nil {
		t.Fatal(err)
	}
}
