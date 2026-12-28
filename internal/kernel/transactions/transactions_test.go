// SPDX-License-Identifier: MIT

package transactions_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func on(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

func day(d int) time.Time { return on(time.March, d) }

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func size(minor int64) *money.Money { m := usd(minor); return &m }

func account(id, name string, kind domain.AccountType, code string) domain.Account {
	a := domain.Account{ID: id, Name: name, Type: kind, Class: domain.ClassAsset, OwnerID: domain.GroupOwnerID,
		Scope: domain.ScopeShared, Currency: code, OpeningBalance: money.New(0, code)}
	if kind == domain.TypeCreditCard {
		a.Class, a.LiabilitySign = domain.ClassLiability, domain.LiabilityNegativeOwed
	}
	return a
}

func spent(id, payee, category string, at time.Time, minor int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "checking", Payee: payee, Desc: payee, CategoryID: category, Date: at,
		Amount: usd(-minor), Source: domain.TxnSourceManual, Reviewed: category != ""}
}

// household has one of everything a list can show. Today is 18 March 2026.
func household(t testing.TB, options ...func(*kernel.Config)) (*kerneltest.Fixture, transactions.API) {
	t.Helper()
	f := kerneltest.New(t, append([]func(*kernel.Config){func(c *kernel.Config) {
		c.Reactions = append(c.Reactions, transactions.Reactions()...)
		c.Invariants = append(c.Invariants, transactions.Invariants()...)
	}}, options...)...)
	_, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.1})})
	}})
	if err != nil {
		t.Fatal(err)
	}
	checking := account("checking", "Checking", domain.TypeChecking, "USD")
	checking.OpeningBalance, checking.InstitutionID = usd(1000_00), "bank"
	old := account("old", "Old", domain.TypeSavings, "USD")
	old.Archived = true
	kerneltest.Seed(t, f, kernel.Institutions, domain.Institution{ID: "bank", Name: "First Bank"}, domain.Institution{ID: "other", Name: "Other Bank"})
	kerneltest.Seed(t, f, kernel.Accounts, checking, old,
		account("savings", "Savings", domain.TypeSavings, "USD"), account("card", "Visa", domain.TypeCreditCard, "USD"),
		account("euro", "Euro", domain.TypeChecking, "EUR"), account("swiss", "Swiss", domain.TypeChecking, "CHF"))
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Eating", Kind: domain.KindExpense},
		domain.Category{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense, ParentID: "food"},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome})
	kerneltest.Seed(t, f, kernel.Transactions, seeded()...)
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.RefundLink("shoes", "shoes-back", day(12)))
	f.Broken("a list has to mark a transfer without its other side", integrity.CheckTransferOrphan)
	return f, transactions.New(f.Kernel)
}

func seeded() []domain.Transaction {
	first := spent("whole-1", "Whole Foods", "groceries", on(time.February, 10), 40_00)
	first.Desc, first.Source, first.Cleared = "WHOLEFDS 123", domain.TxnSourceImported, true
	pay := spent("pay", "Employer", "pay", day(1), -3000_00)
	back := spent("shoes-back", "Shoe Shop", "", day(12), -30_00)
	split := spent("split", "Costco", "", day(6), 100_00)
	split.Splits = []domain.CategorySplit{{CategoryID: "groceries", Amount: usd(-60_00)}, {CategoryID: "fun", MemberID: "ben", Amount: usd(-40_00)}}
	lunch := spent("lunch", "Lunch", "fun", day(4), 15_00)
	lunch.ExcludeFromReports = true
	out := spent("out", "", "", day(7), 100_00)
	out.TransferAccountID = "savings"
	in := out
	in.ID, in.AccountID, in.TransferAccountID, in.Amount = "in", "savings", "checking", usd(100_00)
	lone := spent("lone", "", "", day(8), 25_00)
	lone.TransferAccountID = "savings"
	cafe := spent("cafe", "Cafe Paris", "fun", day(10), 0)
	cafe.AccountID, cafe.Amount = "euro", money.New(-10_00, "EUR")
	ski := spent("ski", "Ski Pass", "fun", day(11), 0)
	ski.AccountID, ski.Amount = "swiss", money.New(-5_00, "CHF")
	paid := spent("card-back", "Payment", "", day(14), -60_00)
	paid.AccountID = "card"
	note := spent("mystery", "XJ99", "", day(14), 12_00)
	note.Note, note.Tags = "birthday present for Sam", []string{"Gifts"}
	return []domain.Transaction{first, spent("whole-2", "Whole Foods", "groceries", day(2), 42_00),
		spent("whole-3", "Whole Foods", "groceries", day(9), 38_00), spent("whole-4", "Whole Foods", "", day(16), 41_00),
		pay, spent("shoes", "Shoe Shop", "fun", day(5), 80_00), back, split, out, in, lone, lunch,
		spent("concert", "Concert", "fun", day(25), 20_00), cafe, ski, note, spent("card-out", "Card payment", "", day(13), 60_00), paid}
}

func record[T any](t testing.TB, f *kerneltest.Fixture, c kernel.Collection[T], id string) T {
	t.Helper()
	value, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (T, error) { return kernel.Require(r, c, id) })
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func exists[T any](t testing.TB, f *kerneltest.Fixture, c kernel.Collection[T], id string) bool {
	t.Helper()
	ok, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (bool, error) {
		_, ok, err := kernel.Get(r, c, id)
		return ok, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func refs(t testing.TB, api transactions.API, ids ...string) []transactions.Ref {
	t.Helper()
	out, err := api.Refs(t.Context(), ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != len(ids) {
		t.Fatalf("%v: got %v", ids, out)
	}
	return out
}

func done(t testing.TB) func(kernel.Receipt, error) kernel.Receipt {
	return func(receipt kernel.Receipt, err error) kernel.Receipt {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}
}

func codes(t testing.TB, err error) []string {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("got %v, want an InvalidError", err)
	}
	var out []string
	for _, p := range invalid.Problems {
		out = append(out, p.Code)
	}
	return out
}

func refused(t testing.TB, want ...string) func(kernel.Receipt, error) {
	return func(_ kernel.Receipt, err error) {
		t.Helper()
		if got := codes(t, err); !slices.Equal(got, want) {
			t.Errorf("refused with %v, want %v", got, want)
		}
	}
}

func page(t testing.TB, api transactions.API, view transactions.View) transactions.Page {
	t.Helper()
	out, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func rowIDs(p transactions.Page) []string {
	var out []string
	for _, g := range p.Groups {
		for _, r := range g.Rows {
			out = append(out, r.ID)
		}
	}
	return out
}

func same(t testing.TB, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func amounts(totals ...kernel.Total) []int64 {
	var out []int64
	for _, total := range totals {
		out = append(out, total.Amount.Amount)
	}
	return out
}
