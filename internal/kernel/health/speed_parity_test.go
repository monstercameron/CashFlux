// SPDX-License-Identifier: MIT

package health

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/healthscore"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestHealthSharedDuesAndBalancesSeriesParity(t *testing.T) {
	f := kerneltest.New(t)
	now := time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(now)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
	}}); err != nil {
		t.Fatal(err)
	}
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(5000_00)},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: usd(10000_00)},
		domain.Account{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: usd(-1200_00), MinPayment: usd(50_00), CreditLimit: usd(5000_00), DueDayOfMonth: 15},
		domain.Account{ID: "arch", Name: "Old", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", Archived: true},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rent", Label: "Rent", AccountID: "chk", Amount: usd(-1500_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)},
		domain.Recurring{ID: "gym", Label: "Gym", AccountID: "card", Amount: usd(-40_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC)},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b-food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(400_00)},
	)
	var txns []domain.Transaction
	for m := -12; m <= 0; m++ {
		day := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC).AddDate(0, m, 0)
		txns = append(txns,
			domain.Transaction{ID: "in-" + day.Format("200601"), AccountID: "chk", Date: day, Amount: usd(4000_00)},
			domain.Transaction{ID: "fd-" + day.Format("200601"), AccountID: "chk", CategoryID: "food", Date: day.AddDate(0, 0, 5), Amount: usd(-350_00)},
			domain.Transaction{ID: "cd-" + day.Format("200601"), AccountID: "card", CategoryID: "food", Date: day.AddDate(0, 0, 10), Amount: usd(-200_00)},
		)
	}
	// Future transaction must not enter today's balances.
	txns = append(txns, domain.Transaction{ID: "future", AccountID: "chk", Date: now.AddDate(0, 0, 10), Amount: usd(9999_00)})
	kerneltest.Seed(t, f, kernel.Transactions, txns...)

	api := New(f.Kernel)
	got, err := api.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
		h, err := read(r, now)
		if err != nil {
			return 0, err
		}
		month := dateutil.MonthStart(h.today)
		for back := readings - 2; back >= 0; back-- {
			day := dateutil.AddMonths(month, -back).AddDate(0, 0, -1)
			want := healthscore.MeasureOn(h.records, day, true)
			gotPt := h.prior[readings-2-back]
			if !reflect.DeepEqual(gotPt, want) {
				t.Fatalf("prior day %s mismatch:\ngot =%+v\nwant=%+v", day.Format(time.DateOnly), gotPt, want)
			}
		}
		wantNow := healthscore.MeasureOn(h.records, h.today, false)
		if !reflect.DeepEqual(h.now, wantNow) {
			t.Fatalf("today mismatch:\ngot =%+v\nwant=%+v", h.now, wantNow)
		}
		// Compare bills against independent dues.Read(r, now).Regular().
		book, err := dues.Read(r, now)
		if err != nil {
			return 0, err
		}
		_, out, err := book.Regular()
		if err != nil {
			return 0, err
		}
		if got.Kept == nil || !reflect.DeepEqual(got.Kept.Bills, out.Month) {
			t.Fatalf("Kept.Bills mismatch: got=%+v want=%+v", got.Kept, out.Month)
		}
		// Compare dues.ReadFromDebts(ReadDebtsShared) minimums against dues.Read.Minimums.
		sharedDebts, err := kernelread.ReadDebtsShared(r, now, h.records.Accounts, h.records.View.Transactions, h.records.View.Recurring)
		if err != nil {
			return 0, err
		}
		sharedBook, err := dues.ReadFromDebts(r, now, sharedDebts)
		if err != nil {
			return 0, err
		}
		gotMin, err := sharedBook.Minimums()
		if err != nil {
			return 0, err
		}
		wantMin, err := book.Minimums()
		if err != nil {
			return 0, err
		}
		if !reflect.DeepEqual(gotMin, wantMin) {
			t.Fatalf("Minimums mismatch:\ngot =%+v\nwant=%+v", gotMin, wantMin)
		}
		return 0, nil
	}); err != nil {
		t.Fatal(err)
	}
}
