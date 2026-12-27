// SPDX-License-Identifier: MIT

package transactions_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func paidByJob(t *testing.T) (*kerneltest.Fixture, transactions.API) {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions = transactions.Reactions() })
	usd := func(n int64) money.Money { return money.New(n, "USD") }
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "shop", Name: "Shopping", Kind: domain.KindExpense},
		domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
		domain.Category{ID: "bonus", Name: "Bonus", Kind: domain.KindIncome})
	day := f.Kernel.Today().AddDate(0, 0, -1)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "whole", AccountID: "chk", Payee: "Job", Desc: "Job", Date: day, Amount: usd(100_00), CategoryID: "salary", Reviewed: true},
		domain.Transaction{ID: "split", AccountID: "chk", Payee: "Job", Desc: "Job", Date: day, Amount: usd(100_00), Reviewed: true, Splits: []domain.CategorySplit{
			{CategoryID: "salary", Amount: usd(50_00)}, {CategoryID: "bonus", Amount: usd(30_00)}, {CategoryID: "shop", Amount: usd(20_00)}}})
	return f, transactions.New(f.Kernel)
}

// Money back lowers the spending of its category. $100 of salary must not show as -$100 spent, whether
// it is split or not and whichever way the mark is set. Without the mark, and after Undo, all is as before.
func TestMoneyBackTakesIncomeCategoriesOffAndBringsThemBack(t *testing.T) {
	ways := map[string]func(context.Context, transactions.API, transactions.Ref, bool) (kernel.Receipt, error){
		"menu": func(ctx context.Context, api transactions.API, ref transactions.Ref, on bool) (kernel.Receipt, error) {
			return api.SetMoneyBack(ctx, ref, on)
		},
		"several at once": func(ctx context.Context, api transactions.API, ref transactions.Ref, on bool) (kernel.Receipt, error) {
			return api.Change(ctx, transactions.Change{Transactions: []transactions.Ref{ref}, MoneyBack: &on})
		},
		"form": func(ctx context.Context, api transactions.API, ref transactions.Ref, on bool) (kernel.Receipt, error) {
			form, err := api.Form(ctx, ref.ID, transactions.Seed{})
			if err != nil {
				return kernel.Receipt{}, err
			}
			form.SetMoneyBack(&form.Draft, on)
			return api.Edit(ctx, transactions.Edit{Draft: form.Draft, Stamp: ref.Stamp})
		},
	}
	for name, set := range ways {
		for _, id := range []string{"whole", "split"} {
			if name == "form" && id == "whole" {
				continue // the form asks for a spending category itself
			}
			t.Run(name+"/"+id, func(t *testing.T) {
				f, api := paidByJob(t)
				first, before := record(t, f, kernel.Transactions, id), f.Store.Dump()
				mark := func(on bool) kernel.Receipt {
					t.Helper()
					now, err := api.Transaction(t.Context(), id)
					if err != nil {
						t.Fatal(err)
					}
					receipt, err := set(t.Context(), api, now.Ref, on)
					if err != nil {
						t.Fatal(err)
					}
					return receipt
				}
				undo := func(receipt kernel.Receipt, want any, what string) kernel.Receipt {
					t.Helper()
					back, err := f.Undo(t.Context(), receipt)
					if err != nil || !reflect.DeepEqual(want, any(f.Store.Dump())) {
						t.Fatalf("%s: the household is not as it was (%v)", what, err)
					}
					return back
				}

				on := mark(true)
				marked, afterOn := record(t, f, kernel.Transactions, id), f.Store.Dump()
				if !marked.MoneyBack || marked.CategoryID != "" {
					t.Errorf("marked it is %+v", marked)
				}
				if id == "split" {
					got := []string{marked.Splits[0].CategoryID, marked.Splits[1].CategoryID, marked.Splits[2].CategoryID}
					if !reflect.DeepEqual(got, []string{"", "", "shop"}) {
						t.Errorf("the lines are in %q, want income taken off and shopping kept", got)
					}
				}
				redo := undo(on, before, "undo of the mark")
				undo(redo, afterOn, "redo of the mark")

				off := mark(false)
				if now := record(t, f, kernel.Transactions, id); !reflect.DeepEqual(now, first) {
					t.Errorf("without the mark it is\n%+v, before it was\n%+v", now, first)
				}
				undo(off, afterOn, "undo of taking the mark off")
			})
		}
	}
}

// What a person chose while it was money back stays, and a deleted payment leaves nothing behind.
func TestMoneyBackKeepsALaterChoice(t *testing.T) {
	f, api := paidByJob(t)
	ref := func() transactions.Ref {
		t.Helper()
		now, err := api.Transaction(t.Context(), "whole")
		if err != nil {
			t.Fatal(err)
		}
		return now.Ref
	}
	left := func() bool {
		return exists(t, f, kernel.Transactions, "whole") || f.Store.Dump()["appkv"]["cashflux:money-back:whole"] != ""
	}
	shop := "shop"
	for _, step := range []func() (kernel.Receipt, error){
		func() (kernel.Receipt, error) { return api.SetMoneyBack(t.Context(), ref(), true) },
		func() (kernel.Receipt, error) {
			return api.Change(t.Context(), transactions.Change{Transactions: []transactions.Ref{ref()}, CategoryID: &shop})
		},
		func() (kernel.Receipt, error) { return api.SetMoneyBack(t.Context(), ref(), false) },
	} {
		if _, err := step(); err != nil {
			t.Fatal(err)
		}
	}
	if now := record(t, f, kernel.Transactions, "whole"); now.CategoryID != "shop" {
		t.Errorf("the category is %q, want the one chosen last", now.CategoryID)
	}
	if _, err := api.SetMoneyBack(t.Context(), ref(), true); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Remove(t.Context(), []transactions.Ref{ref()}); err != nil {
		t.Fatal(err)
	}
	if left() {
		t.Error("the deleted payment left something behind")
	}
}
