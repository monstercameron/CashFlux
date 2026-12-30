// SPDX-License-Identifier: MIT

package transactions_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/rules"
)

// oldOnes are payments of the year before without a category, as the quick entry of the old app left them:
// looked at. There are 40 shops. A person filed three payments of the first ten in one category, a rule names
// the next one, and three payments of another one are in two categories.
func oldOnes(t *testing.T, f *kerneltest.Fixture, many int) {
	t.Helper()
	shop := func(i int) string { return fmt.Sprintf("Shop %c%c", 'a'+i/10, 'a'+i%10) }
	at := func(i int) time.Time { return time.Date(2025, 1, 1+i%365, 0, 0, 0, 0, time.UTC) }
	all := make([]domain.Transaction, 0, many+33)
	for i := range many {
		row := spent(fmt.Sprintf("old-%04d", i), shop(i%40), "", at(i), int64(100+i))
		row.Reviewed = true
		all = append(all, row)
	}
	for i := range 30 {
		all = append(all, spent(fmt.Sprintf("filed-%d", i), shop(i%10), "fun", at(i), 1_00))
	}
	for i, category := range []string{"fun", "fun", "food"} {
		all = append(all, spent(fmt.Sprintf("either-%d", i), shop(11), category, at(i), 1_00))
	}
	kerneltest.Seed(t, f, kernel.Transactions, all...)
	kerneltest.Seed(t, f, kernel.Rules, rules.Rule{ID: "ten", Match: shop(10), SetCategoryID: "food"})
}

func fileOld(t testing.TB, api transactions.API) transactions.OldFiled {
	t.Helper()
	out, err := api.FileOld(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Of thousands of old payments those that are sure get their category, in one step that Activity can undo.
// Nothing else is touched, no amount changes, and what was undone stays undone.
func TestOldPaymentsAreFiled(t *testing.T) {
	const many, sure = 4000, 4000/40*11 + 1 // and whole-4 of the household
	f, api := household(t)
	oldOnes(t, f, many)
	year := transactions.View{Time: transactions.Time{Kind: transactions.Year, From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}}
	before, spentBefore, waiting := f.Store.Dump()["transactions"], page(t, api, year).Answer.Spent, review(t, api, everything).Count

	out := fileOld(t, api)
	// card-out, card-back, shoes-back and mystery of the household wait as well.
	same(t, "filed, left", []int{out.Filed, out.Left, len(out.Receipt.Changes)}, []int{sure, many - sure + 1 + 4, sure})
	same(t, "wait", review(t, api, everything).Count, waiting-sure)
	same(t, "spent", page(t, api, year).Answer.Spent, spentBefore)
	for id, want := range map[string]string{"old-0000": "fun", "old-0010": "food", "whole-4": "groceries", "old-0011": "", "old-0012": "", "card-out": ""} {
		got := details(t, api, id)
		same(t, id, []any{got.CategoryID, got.ByItself, got.Waiting}, []any{want, want != "", want == ""})
	}
	after := f.Store.Dump()["transactions"]
	changed := 0
	for id, was := range before {
		if after[id] != was {
			changed++
		}
	}
	same(t, "changed, there", []int{changed, len(after)}, []int{sure, len(before)})

	entry := record(t, f, kernel.History, out.Receipt.EntryID)
	same(t, "an entry with all it needs", []any{entry.Dropped, len(entry.Changes)}, []any{false, sure})
	if _, err := f.Kernel.Reverse(t.Context(), out.Receipt.EntryID, func(*kernel.Tx, kernel.Reversal) error { return nil }); err != nil {
		t.Fatal(err)
	}
	same(t, "undone", f.Store.Dump()["transactions"], before)
	again := fileOld(t, api)
	same(t, "not again", []any{again.Filed, again.Receipt.Changed(), review(t, api, everything).Count}, []any{0, false, waiting})
}

// The receipt undoes it as well, and that does not start it anew either.
func TestUndoingTheReceiptOfOldPayments(t *testing.T) {
	f, api := household(t)
	before := f.Store.Dump()["transactions"]
	out := fileOld(t, api)
	same(t, "filed", out.Filed, 1)
	if _, err := f.Kernel.Undo(t.Context(), out.Receipt); err != nil {
		t.Fatal(err)
	}
	same(t, "undone", f.Store.Dump()["transactions"], before)
	same(t, "not again", fileOld(t, api).Filed, 0)
}

// What a person took off or put off is theirs to decide.
func TestOldPaymentsThatAPersonDecidedAbout(t *testing.T) {
	f, api := household(t)
	oldOnes(t, f, 80)
	done(t)(api.Snooze(t.Context(), refs(t, api, "old-0000")))
	taken := record(t, f, kernel.Transactions, "old-0010")
	taken.Filing = domain.FilingRefused
	kerneltest.Seed(t, f, kernel.Transactions, taken)
	same(t, "filed", fileOld(t, api).Filed, 2*11+1-2)
	same(t, "left alone", []string{details(t, api, "old-0000").CategoryID, details(t, api, "old-0010").CategoryID}, []string{"", ""})
}

// Whoever may only look changes nothing, and neither does a save that fails. Both leave it to be done.
func TestOldPaymentsWait(t *testing.T) {
	f, api := household(t)
	before := f.Store.Dump()
	f.Identity.Become(domain.RoleViewer)
	if out, err := api.FileOld(t.Context()); !errors.Is(err, kernel.ErrForbidden) || out.Filed != 0 {
		t.Errorf("a viewer: %+v %v", out, err)
	}
	f.Identity.Become(domain.RoleOwner)
	broken := errors.New("the disk is full")
	f.Store.FailCommits(broken)
	if out, err := api.FileOld(t.Context()); !errors.Is(err, broken) || out.Filed != 0 {
		t.Errorf("a failed save: %+v %v", out, err)
	}
	f.Store.FailCommits(nil)
	same(t, "nothing saved", f.Store.Dump(), before)
	same(t, "then it is done", fileOld(t, api).Filed, 1)
}

// An empty household stays as it is, and when its payments come from another device they are looked at.
func TestAnEmptyHouseholdHasNoOldPayments(t *testing.T) {
	f := kerneltest.New(t)
	api, before := transactions.New(f.Kernel), f.Store.Dump()
	out := fileOld(t, api)
	same(t, "nothing", []any{out.Filed, out.Left, out.Receipt.Changed()}, []any{0, 0, false})
	same(t, "as it was", f.Store.Dump(), before)
	kerneltest.Seed(t, f, kernel.Accounts, account("checking", "Checking", domain.TypeChecking, "USD"))
	kerneltest.Seed(t, f, kernel.Transactions, spent("late", "Kiosk", "", day(2), 1_00))
	same(t, "one came", fileOld(t, api).Left, 1)
}

// Transactions says how many payments the app sorted by itself and leads to them, until somebody has looked at them.
func TestWhatTheAppSortedIsSaid(t *testing.T) {
	f, api := household(t)
	oldOnes(t, f, 80)
	said := func(view transactions.View) int {
		t.Helper()
		return page(t, api, view).Sorted
	}
	sorted := transactions.View{Time: allDays, State: transactions.Sorted}
	same(t, "before", said(transactions.View{}), 0)

	const filed = 2*11 + 1
	receipt := fileOld(t, api).Receipt
	same(t, "said, listed", []int{said(transactions.View{}), page(t, api, sorted).Count}, []int{filed, filed})
	same(t, "said over its own list", said(sorted), 0)
	account := transactions.View{Time: allDays, AccountIDs: []string{"card"}}
	listed := account
	listed.State = transactions.Sorted
	same(t, "of one account", said(account), page(t, api, listed).Count)

	done(t)(api.Accept(t.Context(), refs(t, api, "old-0000", "old-0010")))
	same(t, "after a look at two", []int{said(transactions.View{}), page(t, api, sorted).Count}, []int{filed - 2, filed - 2})
	if _, err := f.Kernel.Reverse(t.Context(), receipt.EntryID, func(*kernel.Tx, kernel.Reversal) error { return nil }); err == nil {
		same(t, "undone", said(transactions.View{}), 0)
	}
}
