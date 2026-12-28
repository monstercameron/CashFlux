// SPDX-License-Identifier: MIT

package activity

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What a refusal says names the record that it is about, and the records are those whose change makes the breach another
// one: also the category that decides whether a payment is right, and the match that says what it is for.
func TestABreachOfTheBooksNamesItsRecords(t *testing.T) {
	day := time.Date(2026, time.March, 3, 0, 0, 0, 0, time.UTC)
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	f := kerneltest.New(t)
	f.Broken("one breach of each kind that names its records in its own way", integrity.CheckCategoryDirection, integrity.CheckMoneyBackCategory,
		integrity.CheckPaidTwice, integrity.CheckPaysTwoDates, integrity.CheckBudgetLimit, integrity.CheckGoalArithmetic)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome}, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	paid := func(id string, minor int64, change func(*domain.Transaction)) domain.Transaction {
		out := domain.Transaction{ID: id, AccountID: "chk", Date: day, Desc: id, Payee: id, Amount: usd(minor)}
		if change != nil {
			change(&out)
		}
		return out
	}
	kerneltest.Seed(t, f, kernel.Transactions,
		paid("dues", -30_00, func(p *domain.Transaction) { p.CategoryID = "pay" }),
		paid("parts", -30_00, func(p *domain.Transaction) {
			p.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: usd(-10_00)}, {CategoryID: "pay", Amount: usd(-20_00)}}
		}),
		paid("refund", 5_00, func(p *domain.Transaction) { p.CategoryID, p.MoneyBack = "pay", true }),
		paid("rent 1", -900_00, nil), paid("rent 2", -900_00, nil))
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-900_00), Cadence: domain.CadenceMonthly, NextDue: day.AddDate(0, 2, 0), AccountID: "chk"})
	match := func(id, payment string, due time.Time) domain.TxnLink {
		return domain.TxnLink{ID: id, Kind: domain.TxnLinkBillMatch, TxnIDs: []string{payment}, RecurringID: "rent", OccurrenceDate: due}
	}
	kerneltest.Seed(t, f, kernel.TxnLinks, match("one", "rent 1", day), match("two", "rent 2", day), match("three", "rent 2", day.AddDate(0, 1, 0)))
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "b", Name: "Eating out", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(-5_00)})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "g", Name: "Roof", TargetAmount: usd(100_00), CurrentAmount: usd(-1_00)})

	found, err := kernel.Query(context.Background(), f.Kernel, func(r kernel.Reader) ([]kernel.Breach, error) { return tiesOut(day)(r, kernel.Touched{}) })
	if err != nil {
		t.Fatal(err)
	}
	payment := func(id string) kernel.RecordRef { return kernel.RefOf(kernel.Transactions, id) }
	category := func(id string) kernel.RecordRef { return kernel.RefOf(kernel.Categories, id) }
	link := func(id string) kernel.RecordRef { return kernel.RefOf(kernel.TxnLinks, id) }
	for _, want := range []struct {
		check   integrity.Check
		args    []any
		records []kernel.RecordRef
	}{
		{integrity.CheckCategoryDirection, []any{"dues", "Salary"}, []kernel.RecordRef{payment("dues"), category("pay")}},
		{integrity.CheckCategoryDirection, []any{"parts", "Salary"}, []kernel.RecordRef{payment("parts"), category("food"), category("pay")}},
		{integrity.CheckMoneyBackCategory, []any{"refund"}, []kernel.RecordRef{payment("refund"), category("pay")}},
		{integrity.CheckPaidTwice, []any{"Rent", day}, []kernel.RecordRef{payment("rent 1"), payment("rent 2"), link("one"), link("two")}},
		{integrity.CheckPaysTwoDates, []any{"rent 2"}, []kernel.RecordRef{payment("rent 2"), link("two"), link("three")}},
		{integrity.CheckBudgetLimit, []any{"Eating out"}, []kernel.RecordRef{{Table: kernel.Budgets.Table(), ID: "b"}}},
		{integrity.CheckGoalArithmetic, []any{"Roof"}, []kernel.RecordRef{{Table: kernel.Goals.Table(), ID: "g"}}},
	} {
		i := slices.IndexFunc(found, func(b kernel.Breach) bool {
			return b.Problem.Code == RuleBooks+string(want.check) && slices.Equal(b.Problem.Args, want.args)
		})
		if i < 0 {
			t.Errorf("%s with %v is not found", want.check, want.args)
			continue
		}
		got := found[i].Records
		if len(got) != len(want.records) || slices.ContainsFunc(want.records, func(ref kernel.RecordRef) bool { return !slices.Contains(got, ref) }) {
			t.Errorf("%s is about %v, want %v", want.check, got, want.records)
		}
	}
	if t.Failed() {
		for _, b := range found {
			t.Logf("%+v", b)
		}
	}
}
