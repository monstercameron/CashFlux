// SPDX-License-Identifier: MIT

package transactions_test

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// What the app filed by itself says so and is taken back in one step. After that the payee is not filed
// the same way again, until a person files that payment.
func TestTakingBackWhatTheAppFiled(t *testing.T) {
	f, api := household(t)
	for i := range 3 {
		kerneltest.Seed(t, f, kernel.Transactions, spent(fmt.Sprintf("kiosk-%d", i), "Kiosk", "fun", day(i+1), 5_00))
	}
	arrive := func(id string) transactions.Details {
		t.Helper()
		ctx := kernel.Through(t.Context(), kernel.Cause{Kind: kernel.CauseImport, ID: "file"})
		done(t)(api.Add(ctx, transactions.Draft{ID: id, Amount: size(5_00), Payee: "Kiosk", AccountID: "checking", Day: day(17)}))
		return details(t, api, id)
	}
	waiting := review(t, api, everything).Count
	first := arrive("first")
	same(t, "filed", []any{first.CategoryID, first.ByItself, first.Waiting}, []any{"fun", true, false})

	receipt := done(t)(api.Unfile(t.Context(), refs(t, api, "first")))
	out := details(t, api, "first")
	same(t, "taken back", []any{out.CategoryID, out.ByItself, out.Waiting, out.Amount}, []any{"", false, true, first.Amount})
	same(t, "waits", review(t, api, everything).Count, waiting+1)
	same(t, "not the same way again", arrive("second").CategoryID, "")

	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	same(t, "undone", []any{details(t, api, "first").CategoryID, details(t, api, "first").ByItself}, []any{"fun", true})
	same(t, "again as before", arrive("third").CategoryID, "fun")

	done(t)(api.Unfile(t.Context(), refs(t, api, "third")))
	done(t)(api.Categorize(t.Context(), transactions.Categorized{Transactions: refs(t, api, "third"), CategoryID: "food"}))
	same(t, "two answers", arrive("fourth").CategoryID, "")
}

// Only what nobody chose can be taken back, or it would be a way to leave a payment without a category.
func TestAPersonsChoiceIsNotTakenBack(t *testing.T) {
	f, api := household(t)
	bank := spent("bank", "Kiosk", "fun", day(3), 5_00)
	bank.Source, bank.Reviewed = domain.TxnSourceImported, false
	kerneltest.Seed(t, f, kernel.Transactions, bank)
	same(t, "marked", details(t, api, "bank").ByItself, true)
	for _, id := range []string{"shoes", "mystery", "out", "split"} {
		same(t, id, details(t, api, id).ByItself, false)
		refused(t, transactions.ProblemCategory)(api.Unfile(t.Context(), refs(t, api, "bank", id)))
	}
	done(t)(api.Accept(t.Context(), refs(t, api, "bank")))
	same(t, "confirmed", details(t, api, "bank").ByItself, false)
	refused(t, transactions.ProblemCategory)(api.Unfile(t.Context(), refs(t, api, "bank")))
	refused(t, transactions.ProblemNothingChosen)(api.Unfile(t.Context(), nil))
	same(t, "kept", record(t, f, kernel.Transactions, "bank").CategoryID, "fun")
}

// A category that another device deleted, and a payment without one from there, wait and are counted. Every
// answer still comes, no amount changes, and filing them ends it.
func TestAnotherDeviceDeletesACategory(t *testing.T) {
	f, api := household(t)
	view := transactions.View{Time: allDays}
	before, waiting := page(t, api, view), review(t, api, everything).Count
	arrived := spent("arrived", "Kiosk", "", day(9), 1_00)
	kerneltest.Seed(t, f, kernel.Transactions, arrived)
	if _, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.sync", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Categories, "groceries")
		return err
	}}); err != nil {
		t.Fatal(err)
	}
	// whole-1, whole-2 and whole-3 were in it, and a part of split.
	same(t, "wait", review(t, api, everything).Count, waiting+5)
	after := page(t, api, view)
	same(t, "listed", after.Count, before.Count+1)
	same(t, "spent", after.Answer.Spent.Amount, usd(before.Answer.Spent.Amount.Amount+1_00))
	for _, id := range []string{"arrived", "whole-1", "split"} {
		got := details(t, api, id)
		same(t, id, []any{got.NoCategory, got.Waiting}, []any{true, true})
	}
	done(t)(api.Categorize(t.Context(), transactions.Categorized{Transactions: refs(t, api, "arrived", "whole-1", "whole-2", "whole-3", "split"), CategoryID: "food"}))
	same(t, "filed", review(t, api, everything).Count, waiting)
}

func details(t testing.TB, api transactions.API, id string) transactions.Details {
	t.Helper()
	out, err := api.Transaction(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
