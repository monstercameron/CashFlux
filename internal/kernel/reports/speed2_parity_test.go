// SPDX-License-Identifier: MIT

package reports

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

func TestReportsBoundedBookAndSharedSidesParity(t *testing.T) {
	d := func(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }
	now := d(2026, 3, 18)

	fx := kerneltest.New(t)
	if _, err := fx.Do(t.Context(), kernel.Command{
		Name:  "test",
		Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{
				BaseCurrency: "USD",
				FXRates:      currency.Quotes(map[string]float64{"EUR": 1.25}),
			})
		},
	}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, fx, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
		domain.Account{ID: "eur", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"},
		domain.Account{ID: "gbp", Name: "Pound", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "GBP"},
		domain.Account{ID: "arch", Name: "Old Card", Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed, Type: domain.TypeCreditCard, Currency: "USD", Archived: true},
	)
	kerneltest.Seed(t, fx, kernel.Categories,
		domain.Category{ID: "inc", Name: "Salary", Kind: domain.KindIncome},
		domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed},
		domain.Category{ID: "work", Name: "Office", Kind: domain.KindExpense, Deductible: true, TaxLine: "18"},
		domain.Category{ID: "shop", Name: "Shop", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, fx, kernel.Transactions,
		domain.Transaction{ID: "old-inc", AccountID: "chk", Date: d(2025, 1, 10), Amount: money.New(400000, "USD"), CategoryID: "inc"},
		domain.Transaction{ID: "old-buy", AccountID: "chk", Date: d(2025, 12, 20), Amount: money.New(-30000, "USD"), CategoryID: "work"},
		domain.Transaction{ID: "cross-yr-ref", AccountID: "chk", Date: d(2026, 1, 15), Amount: money.New(10000, "USD"), CategoryID: "work"},
		domain.Transaction{ID: "feb-inc", AccountID: "chk", Date: d(2026, 2, 1), Amount: money.New(300000, "USD"), CategoryID: "inc"},
		domain.Transaction{ID: "feb-rent", AccountID: "chk", Date: d(2026, 2, 2), Amount: money.New(-100000, "USD"), CategoryID: "home"},
		domain.Transaction{ID: "mar-inc", AccountID: "chk", Date: d(2026, 3, 1), Amount: money.New(350000, "USD"), CategoryID: "inc"},
		domain.Transaction{ID: "mar-split", AccountID: "chk", Date: d(2026, 3, 2), Amount: money.New(-120000, "USD"), Splits: []domain.CategorySplit{
			{CategoryID: "home", Amount: money.New(-100000, "USD")},
			{CategoryID: "work", Amount: money.New(-20000, "USD")},
		}},
		domain.Transaction{ID: "mar-eur", AccountID: "eur", Date: d(2026, 3, 5), Amount: money.New(-2000, "EUR"), CategoryID: "shop"},
		domain.Transaction{ID: "mar-gbp-norate", AccountID: "gbp", Date: d(2026, 3, 5), Amount: money.New(-1500, "GBP"), CategoryID: "shop"},
		domain.Transaction{ID: "mar-arch", AccountID: "arch", Date: d(2026, 3, 6), Amount: money.New(-4000, "USD"), CategoryID: "shop"},
		domain.Transaction{ID: "mar-xfer-1", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "t1", Date: d(2026, 3, 7), Amount: money.New(-50000, "USD")},
		domain.Transaction{ID: "mar-xfer-2", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "t1", Date: d(2026, 3, 7), Amount: money.New(50000, "USD")},
		domain.Transaction{ID: "mar-twin-1", AccountID: "chk", Date: d(2026, 3, 8), Amount: money.New(-2500, "USD")},
		domain.Transaction{ID: "mar-twin-2", AccountID: "sav", Date: d(2026, 3, 8), Amount: money.New(2500, "USD")},
		domain.Transaction{ID: "future", AccountID: "chk", Date: d(2026, 4, 1), Amount: money.New(-9999, "USD"), CategoryID: "shop"},
		domain.Transaction{ID: "damaged", AccountID: "chk", Date: time.Time{}, Amount: money.Zero("USD")},
	)
	kerneltest.Seed(t, fx, kernel.TxnLinks, domain.TxnLink{
		ID: "ref1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"old-buy", "cross-yr-ref"},
	})

	views := []View{
		{Time: Time{Kind: Month, From: d(2026, 3, 1)}},
		{Time: Time{Kind: Months, Months: 3}},
		{Time: Time{Kind: Year, From: d(2026, 1, 1)}},
		{Time: Time{Kind: AllDays}},
		{Time: Time{Kind: Month, From: d(2026, 3, 1)}, AccountIDs: []string{"chk", "arch"}},
	}
	_, err := kernel.Query(t.Context(), fx.Kernel, func(r kernel.Reader) (struct{}, error) {
		for _, view := range views {
			f, err := read(r, now, "")
			if err != nil {
				return struct{}{}, err
			}
			fRef, err := read(r, now, "")
			if err != nil {
				return struct{}{}, err
			}
			rGot, err := f.reportOf(view)
			if err != nil {
				return struct{}{}, err
			}
			rRef, err := fRef.reportOf(view)
			if err != nil {
				return struct{}{}, err
			}
			// Reference uses unbounded lookback.New.
			rRef.book, err = fRef.books(view, time.Time{}, time.Time{})
			if err != nil {
				return struct{}{}, err
			}

			// Compare Flow, Rows, Habits, and Scope across span and before.
			periods := []lookback.Period{rGot.span.period()}
			if rGot.before != nil {
				periods = append(periods, rGot.before.period())
			}
			for _, p := range periods {
				gf, err := rGot.book.Flow(p)
				if err != nil {
					return struct{}{}, err
				}
				wf, err := rRef.book.Flow(p)
				if err != nil {
					return struct{}{}, err
				}
				if !reflect.DeepEqual(gf, wf) {
					t.Fatalf("bounded Flow differs for %+v period %+v: got %+v want %+v", view, p, gf, wf)
				}
				gs, err := rGot.book.Scope(p)
				if err != nil {
					return struct{}{}, err
				}
				ws, err := rRef.book.Scope(p)
				if err != nil {
					return struct{}{}, err
				}
				if !reflect.DeepEqual(gs, ws) {
					t.Fatalf("bounded Scope differs for %+v period %+v: got %+v want %+v", view, p, gs, ws)
				}
				gh, err := rGot.book.Habits(p, f.first)
				if err != nil {
					return struct{}{}, err
				}
				wh, err := rRef.book.Habits(p, fRef.first)
				if err != nil {
					return struct{}{}, err
				}
				if !reflect.DeepEqual(gh, wh) {
					t.Fatalf("bounded Habits differs for %+v period %+v: got %+v want %+v", view, p, gh, wh)
				}
				for _, side := range []lookback.Side{lookback.Out, lookback.In} {
					gr, err := rGot.book.Rows(p, side, lookback.ByCategory(f.root))
					if err != nil {
						return struct{}{}, err
					}
					wr, err := rRef.book.Rows(p, side, lookback.ByCategory(fRef.root))
					if err != nil {
						return struct{}{}, err
					}
					if !reflect.DeepEqual(gr, wr) {
						t.Fatalf("bounded Rows differs for %+v period %+v side %d: got %+v want %+v", view, p, side, gr, wr)
					}
				}
			}

			// Compare deductible (including cross-year refund) against unbounded lookback.New.
			for _, year := range []int{2025, 2026} {
				_, gotSum, err := f.deductible(year)
				if err != nil {
					return struct{}{}, err
				}
				unboundedDed, err := lookback.New(fRef.all, fRef.links, fRef.rates, fRef.today, lookback.Asked{
					Line: func(_ domain.Transaction, line counted.Line) bool { return fRef.category[line.CategoryID].Deductible },
				})
				if err != nil {
					return struct{}{}, err
				}
				rows, err := unboundedDed.Rows(fRef.year(year).period(), lookback.Out, lookback.ByCategory(func(id string) string { return id }))
				if err != nil {
					return struct{}{}, err
				}
				wantSum := kernel.Total{Amount: fRef.zero(), Missing: lookback.Currencies(rows)}
				for _, row := range rows {
					if row.NoRate == "" && !row.Amount.IsZero() {
						wantSum.Amount, err = wantSum.Amount.Add(row.Amount)
						if err != nil {
							return struct{}{}, err
						}
					}
				}
				if !reflect.DeepEqual(gotSum, wantSum) {
					t.Fatalf("deductible sum differs for year %d: got %+v want %+v", year, gotSum, wantSum)
				}
			}

			// Compare cached transferSides against fresh transferpair.NewSides.
			fresh := transferpair.NewSides(fRef.all, fRef.rates, fRef.accounts...)
			cached := f.transferSides()
			if !reflect.DeepEqual(cached.Pairs(), fresh.Pairs()) {
				t.Fatalf("cached transferSides.Pairs differs from fresh")
			}
			if !reflect.DeepEqual(transferpair.FindUnlinked(f.all, cached, f.accounts), transferpair.FindUnlinked(fRef.all, fresh, fRef.accounts)) {
				t.Fatalf("cached FindUnlinked differs from fresh")
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
