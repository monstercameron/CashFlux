// SPDX-License-Identifier: MIT

package dashboard

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountview"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestCashBeforeAndForecastMatchLegacyBalanceThrough(t *testing.T) {
	today := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	k := kerneltest.New(t)
	rng := rand.New(rand.NewPCG(301, 301))

	accounts := []domain.Account{
		{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(250000, "USD")},
		{ID: "eur", Name: "Euro Cash", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: money.New(100000, "EUR")},
		{ID: "gbp", Name: "Pound Cash", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "GBP", OpeningBalance: money.New(50000, "GBP")},
		{ID: "arch", Name: "Archived Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(90000, "USD"), Archived: true},
		{ID: "card", Name: "Credit Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", CreditLimit: money.New(300000, "USD")},
	}
	txns := make([]domain.Transaction, 0, 120)
	for i := 0; i < 100; i++ {
		acct := accounts[rng.IntN(len(accounts))]
		// Past 60 days through future +100 days (covers cashBefore and 0/30/60/90 forecast).
		offset := rng.IntN(160) - 60
		amt := money.New(int64(rng.IntN(40000)-20000), acct.Currency)
		txns = append(txns, domain.Transaction{
			ID: fmt.Sprintf("t-%03d", i), AccountID: acct.ID, Date: today.AddDate(0, 0, offset),
			Amount: amt, Cleared: true, Source: domain.TxnSourceManual,
		})
	}
	// Linked refund across months + archived account movement + future transaction.
	txns = append(txns,
		domain.Transaction{ID: "exp-1", AccountID: "chk", Date: today.AddDate(0, -1, 0), Amount: money.New(-45000, "USD"), Cleared: true, Source: domain.TxnSourceManual},
		domain.Transaction{ID: "ref-1", AccountID: "chk", Date: today.AddDate(0, 0, -2), Amount: money.New(45000, "USD"), Cleared: true, Source: domain.TxnSourceManual},
		domain.Transaction{ID: "fut-1", AccountID: "chk", Date: today.AddDate(0, 0, 35), Amount: money.New(120000, "USD"), Cleared: true, Source: domain.TxnSourceManual},
		domain.Transaction{ID: "arch-1", AccountID: "arch", Date: today.AddDate(0, 0, -1), Amount: money.New(30000, "USD"), Cleared: true, Source: domain.TxnSourceManual},
	)
	link := domain.TxnLink{ID: "lnk-1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"exp-1", "ref-1"}}

	if _, err := k.Do(t.Context(), kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.1})}); err != nil {
			return err
		}
		for _, a := range accounts {
			if err := kernel.Put(tx, kernel.Accounts, a); err != nil {
				return err
			}
		}
		for _, txn := range txns {
			if err := kernel.Put(tx, kernel.Transactions, txn); err != nil {
				return err
			}
		}
		return kernel.Put(tx, kernel.TxnLinks, link)
	}}); err != nil {
		t.Fatal(err)
	}

	_, err := kernel.Query(t.Context(), k.Kernel, func(r kernel.Reader) (struct{}, error) {
		f, err := read(r, today, today, "")
		if err != nil {
			return struct{}{}, err
		}
		gotPast, err := f.cashBefore()
		if err != nil {
			return struct{}{}, err
		}
		gotForecast, err := f.forecast()
		if err != nil {
			return struct{}{}, err
		}

		// Legacy reference cashBefore using ledger.BalanceThrough inside the days loop.
		spend, err := f.toSpend()
		if err != nil {
			return struct{}{}, err
		}
		from := balancesheet.Opens(ledger.Begins(spend.Accounts, f.all, f.now), f.today, 1)
		theirs := slices.DeleteFunc(slices.Clone(f.all), func(t domain.Transaction) bool {
			return !slices.ContainsFunc(spend.Accounts, func(a domain.Account) bool { return a.ID == t.AccountID })
		})
		var wantPast []CashDay
		for _, day := range balancesheet.Moments(from, f.today, 0) {
			balances := make([]money.Money, len(spend.Accounts))
			for i, account := range spend.Accounts {
				if balances[i], err = ledger.BalanceThrough(account, theirs, day); err != nil {
					return struct{}{}, err
				}
			}
			held, err := f.sum(balances)
			if err != nil {
				return struct{}{}, err
			}
			wantPast = append(wantPast, CashDay{Day: day, Amount: held.Amount})
		}
		if !reflect.DeepEqual(wantPast, gotPast) {
			t.Fatalf("cashBefore mismatch\nwant: %+v\ngot:  %+v", wantPast, gotPast)
		}

		// Legacy reference forecast scanning f.all directly for every (step, account).
		planned := accountview.PrepareProjectionInputs(f.recurring)
		legacyAfter := func(days int) (kernel.Total, error) {
			sum, err := kernel.NewSummer(f.r)
			if err != nil {
				return kernel.Total{}, err
			}
			for _, account := range spend.Accounts {
				bal, err := ledger.BalanceThrough(account, f.all, f.today.AddDate(0, 0, days))
				if err != nil {
					return kernel.Total{}, err
				}
				proj, err := planned.ProjectFor(account, bal, f.today, days)
				if err != nil {
					return kernel.Total{}, err
				}
				if err := sum.Add(money.New(proj.End, bal.Currency)); err != nil {
					return kernel.Total{}, err
				}
			}
			return sum.Total(), nil
		}
		wantForecast := &Forecast{Accounts: len(spend.Accounts)}
		for _, step := range []struct {
			days  int
			total *kernel.Total
		}{{0, &wantForecast.Today}, {30, &wantForecast.In30}, {60, &wantForecast.In60}, {90, &wantForecast.In90}} {
			if *step.total, err = legacyAfter(step.days); err != nil {
				return struct{}{}, err
			}
		}
		if !reflect.DeepEqual(wantForecast, gotForecast) {
			t.Fatalf("forecast mismatch\nwant: %+v\ngot:  %+v", wantForecast, gotForecast)
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
