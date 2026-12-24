// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestDebtsPastMatchesLedgerBalances(t *testing.T) {
	rng := rand.New(rand.NewPCG(473, 2026))
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	today := f.Today()

	accounts := []domain.Account{
		{ID: "card1", Name: "Card 1", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD", OpeningBalance: money.New(50000, "USD")},
		{ID: "card2", Name: "Card 2", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD", OpeningBalance: money.New(120000, "USD")},
	}
	var txns []domain.Transaction
	for i := range 200 {
		acct := accounts[rng.IntN(len(accounts))]
		txns = append(txns, domain.Transaction{
			ID:        fmt.Sprintf("tx-%03d", i),
			AccountID: acct.ID,
			Date:      today.AddDate(0, 0, -rng.IntN(420)),
			Amount:    money.New(int64(rng.IntN(20)-10)*2500, "USD"),
		})
	}
	kerneltest.Seed(t, f, kernel.Accounts, accounts...)
	kerneltest.Seed(t, f, kernel.Transactions, txns...)

	var got []kernelread.DayOwed
	var rates = settings.Settings{BaseCurrency: "USD"}.RatesIn("USD")
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
		debts, err := kernelread.ReadDebts(r, f.Clock.Now())
		if err != nil {
			return 0, err
		}
		got, err = debts.Past(accounts, 12)
		return 0, err
	})
	if err != nil {
		t.Fatal(err)
	}
	// Reference: compute each cutoff independently via ledger.BalancesThrough.
	start := today
	for _, tx := range txns {
		if tx.Date.Before(start) {
			start = tx.Date
		}
	}
	var want []kernelread.DayOwed
	for back := 12; back >= 0; back-- {
		day := today
		if back > 0 {
			day = time.Date(today.Year(), today.Month()-time.Month(back-1), 0, 0, 0, 0, 0, time.UTC)
			if day.Before(start) {
				continue
			}
		}
		stored, err := ledger.BalancesThrough(accounts, txns, day)
		if err != nil {
			t.Fatal(err)
		}
		sum := money.Zero(rates.Base)
		for _, account := range accounts {
			owed := money.New(max(0, -reconcile.Stated(stored[account.ID].Amount, reconcile.ConventionFor(account))), account.Currency)
			sum, err = sum.Add(owed)
			if err != nil {
				t.Fatal(err)
			}
		}
		want = append(want, kernelread.DayOwed{Day: day, Owed: sum})
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Past mismatch:\ngot  %+v\nwant %+v", got, want)
	}
}
