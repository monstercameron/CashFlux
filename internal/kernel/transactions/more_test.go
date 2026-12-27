// SPDX-License-Identifier: MIT

package transactions_test

import (
	"errors"
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestUsualAccount(t *testing.T) {
	f, api := household(t)
	owner := domain.Member{ID: "member-owner", Name: "Kim"}
	owner.Prefs.DefaultAccountID = "savings"
	kerneltest.Seed(t, f, kernel.Members, owner)
	same(t, "the member's", form(t, api, "").AccountID, "savings")
	owner.Prefs.DefaultAccountID = "old"
	kerneltest.Seed(t, f, kernel.Members, owner)
	if _, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", DefaultAccountID: "card"})
	}}); err != nil {
		t.Fatal(err)
	}
	same(t, "the household's", form(t, api, "").AccountID, "card")

	empty := kerneltest.New(t)
	same(t, "none", form(t, transactions.New(empty.Kernel), "").AccountID, "")
	kerneltest.Seed(t, empty, kernel.Accounts, account("a", "Only", domain.TypeSavings, "USD"))
	same(t, "the only one", form(t, transactions.New(empty.Kernel), "").AccountID, "a")
}

// The preview says which matches with a statement a change opens again.
func TestPreviewCountsMatched(t *testing.T) {
	f, api := household(t)
	checking := record(t, f, kernel.Accounts, "checking")
	checking.Reconciliations = []domain.Reconciliation{{At: day(1), StatementDate: on(2, 28), StatementBalance: usd(960_00)}}
	kerneltest.Seed(t, f, kernel.Accounts, checking)
	no := false
	preview, err := api.PreviewChange(t.Context(), transactions.Change{Transactions: refs(t, api, "whole-1", "pay"), Cleared: &no})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "preview", []int{preview.Matched, preview.Changed}, []int{1, 1})

	// Selecting only the unreconciled leg of a transfer must still report Matched when the
	// counterpart leg on the other account was matched with a statement (Change unclears both).
	savings := record(t, f, kernel.Accounts, "savings")
	savings.Reconciliations = []domain.Reconciliation{{At: day(5), StatementDate: day(5), StatementBalance: usd(50_00)}}
	kerneltest.Seed(t, f, kernel.Accounts, savings)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "tr-out", AccountID: "checking", TransferAccountID: "savings", TransferGroupID: "tr-g", Date: day(3), Amount: usd(-50_00), Cleared: true, ClearedAt: day(4)},
		domain.Transaction{ID: "tr-in", AccountID: "savings", TransferAccountID: "checking", TransferGroupID: "tr-g", Date: day(3), Amount: usd(50_00), Cleared: true, ClearedAt: day(4)},
	)
	trPreview, err := api.PreviewChange(t.Context(), transactions.Change{Transactions: refs(t, api, "tr-out"), Cleared: &no})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "transfer counterpart matched", []int{trPreview.Matched, trPreview.Changed}, []int{1, 1})
}

// A budget of one person counts only the parts that are for them.
func TestBudgetOfOnePerson(t *testing.T) {
	f, api := household(t)
	mine := spent("ben-1", "Arcade", "fun", day(9), 9_00)
	mine.SetOwners([]string{"ben"})
	ski := record(t, f, kernel.Transactions, "ski")
	ski.ID = "ben-ski"
	ski.SetOwners([]string{"ben"})
	gift := spent("ben-gift", "Florist", "food", day(9), 21_00)
	gift.Tags = []string{"party"}
	gift.SetOwners([]string{"ben"})
	kerneltest.Seed(t, f, kernel.Transactions, mine, ski, gift)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "ben", Name: "Ben's fun", CategoryID: "fun", Scope: domain.ScopeIndividual,
		OwnerID: "ben", Period: domain.PeriodMonthly, Limit: usd(50_00), TrackedTags: []string{"party"}})
	p := page(t, api, transactions.View{BudgetID: "ben"})
	same(t, "rows", rowIDs(p), []string{"ben-ski", "ben-1", "ben-gift", "split"})
	same(t, "spent", []any{p.Answer.Spent.Amount, p.Answer.Spent.Missing}, []any{usd(70_00), []string{"CHF"}})
	gone := page(t, api, transactions.View{BudgetID: "gone"})
	same(t, "a budget that is gone", []any{gone.Count, gone.About == nil}, []any{0, true})
}

// An amount too large to work with is an error, and never a wrong total.
func TestTooLarge(t *testing.T) {
	f, api := household(t)
	a, b := spent("huge-1", "Huge", "fun", day(2), math.MaxInt64), spent("huge-2", "Huger", "fun", day(2), math.MaxInt64)
	kerneltest.Seed(t, f, kernel.Transactions, a, b)
	f.Broken("the balance cannot be worked out", integrity.CheckBalance)
	if _, err := api.Page(t.Context(), transactions.View{}); err == nil {
		t.Error("the page has a total")
	}
	if _, err := api.Calendar(t.Context(), transactions.View{}); err == nil {
		t.Error("the calendar has a total")
	}
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "huge-1", AccountID: "checking", Date: day(2), Amount: usd(math.MinInt64)})
	_, details := api.Transaction(t.Context(), "huge-1")
	_, form := api.Form(t.Context(), "huge-1", transactions.Seed{})
	_, split := api.SplitForm(t.Context(), "huge-1")
	_, check := api.CheckSplit(t.Context(), transactions.Split{Ref: transactions.Ref{ID: "huge-1"}})
	_, saved := api.SaveTemplate(t.Context(), "t", "huge-1")
	for i, err := range []error{details, form, split, check, saved} {
		if err == nil {
			t.Errorf("%d: worked with an amount that has no opposite", i)
		}
	}
}

func TestOfferWithoutARate(t *testing.T) {
	f, api := household(t)
	in := spent("franc-in", "Exchange", "", day(12), 0)
	in.AccountID, in.Amount = "swiss", money.New(60_00, "CHF")
	kerneltest.Seed(t, f, kernel.Transactions, in)
	for _, l := range counterparts(t, api, "card-out").Likely {
		if l.ID == "franc-in" {
			t.Error("offered amounts that cannot be compared")
		}
	}
	if _, err := api.Counterparts(t.Context(), "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("gone: %v", err)
	}
	if _, err := api.Filing(t.Context(), "gone", transactions.View{}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("gone: %v", err)
	}
	if _, err := api.LinkOffer(t.Context(), "gone", ""); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("gone: %v", err)
	}
}

func TestAddRule(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "nameless", AccountID: "checking", Date: day(2), Amount: usd(-5)})
	refused(t, transactions.ProblemPayee)(api.Categorize(t.Context(), transactions.Categorized{Transactions: refs(t, api, "nameless"), CategoryID: "fun", RuleID: "r"}))
	choice := transactions.Categorized{Transactions: refs(t, api, "mystery"), CategoryID: "fun", RuleID: "r"}
	done(t)(api.Categorize(t.Context(), choice))
	choice.Transactions = refs(t, api, "whole-4")
	if _, err := api.Categorize(t.Context(), choice); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("the id of another rule: %v", err)
	}
}

// FuzzSplitByAmount checks that a split is saved only when its parts add up to the transaction (#304).
func FuzzSplitByAmount(f *testing.F) {
	for _, seed := range [][3]int64{{500, 700, 0}, {500, 0, 1}, {1200, 1, 0}, {-1, 1201, 0}, {math.MaxInt64, 1, 0}} {
		f.Add(seed[0], seed[1], seed[2] == 1)
	}
	f.Fuzz(func(t *testing.T, first, second int64, open bool) {
		h, api := household(t)
		split := transactions.Split{Ref: refs(t, api, "mystery")[0], Lines: []transactions.SplitLine{{CategoryID: "food", Amount: size(first)}, {CategoryID: "fun"}}}
		if !open {
			split.Lines[1].Amount = size(second)
		}
		_, err := api.Split(t.Context(), split)
		got := record(t, h, kernel.Transactions, "mystery")
		if err == nil && (!got.HasSplits() || !got.SplitsReconcile()) {
			t.Errorf("%d and %d were saved as %v", first, second, got.Splits)
		}
		if err != nil && got.HasSplits() {
			t.Errorf("refused, and saved %v", got.Splits)
		}
		if fits := open && first > 0 && first < 1200 || !open && first > 0 && second > 0 && first == 1200-second; fits != (err == nil) {
			t.Errorf("%d and %d (%v): %v", first, second, open, err)
		}
	})
}

// FuzzTransferKeepsWorth checks that joining and editing a transfer changes no worth beyond what a
// person types, and that undoing it restores everything (#303).
func FuzzTransferKeepsWorth(f *testing.F) {
	f.Add(int64(100), int64(5000), true)
	f.Add(int64(1), int64(math.MaxInt64), false)
	f.Fuzz(func(t *testing.T, amount, next int64, comesIn bool) {
		if amount <= 0 || amount > 1<<40 || next <= 0 || next > 1<<40 {
			return
		}
		h, api := household(t)
		x := spent("x", "Bank", "", day(16), amount)
		if comesIn {
			x.Amount = usd(amount)
		}
		kerneltest.Seed(t, h, kernel.Transactions, x)
		before := h.Store.Dump()
		receipt := done(t)(api.MakeTransfer(t.Context(), transactions.Pairing{Transaction: refs(t, api, "x")[0], NewID: "y", AccountID: "card"}))
		sum := func() int64 {
			return record(t, h, kernel.Transactions, "x").Amount.Amount + record(t, h, kernel.Transactions, "y").Amount.Amount
		}
		same(t, "made", sum(), int64(0))
		edit := form(t, api, "y")
		edit.Amount = size(next)
		done(t)(api.Edit(t.Context(), edit.Edit))
		same(t, "edited", sum(), int64(0))
		if amount == next {
			if _, err := h.Kernel.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			same(t, "undone", h.Store.Dump(), before)
		}
	})
}

// A record that cannot be read is an error wherever it is needed, and nothing is saved then.
func TestUnreadableRecords(t *testing.T) {
	needed := map[string]bool{"transactions": true, "accounts": true, "categories": true, "members": true, "txnlinks": true, "payeealiases": true}
	for _, table := range []string{"transactions", "accounts", "categories", "members", "txnlinks", "payeealiases", kernel.Rules.Table(), kernel.Budgets.Table(),
		kernel.Events.Table(), kernel.CustomFields.Table(), kernel.DebtPayments.Table(), kernel.Goals.Table(), kernel.Institutions.Table(), kernel.Recurring.Table(), kernel.DebtPayeeRules.Table()} {
		t.Run(table, func(t *testing.T) {
			f, api := household(t)
			f.Unreadable("a damaged record has to be an error")
			ids := refs(t, api, "mystery", "whole-4", "shoes")
			f.Store.Write(t, table, "damaged", 7)
			before, ctx := f.Store.Dump(), t.Context()
			_, page := api.Page(ctx, transactions.View{AccountIDs: []string{"checking"}})
			_, review := api.Review(ctx, everything)
			_, details := api.Transaction(ctx, "mystery")
			_, form := api.Form(ctx, "mystery", transactions.Seed{})
			_, blank := api.Form(ctx, "", transactions.Seed{Line: "5 x"})
			_, offer := api.LinkOffer(ctx, "mystery", "a")
			_, filing := api.Filing(ctx, "mystery", everything)
			_, export := api.Export(ctx, transactions.View{}, nil)
			reads := []error{page, review, details, form, blank, offer, filing, export}
			failed := 0
			for _, err := range reads {
				if err != nil {
					failed++
				}
			}
			if failed == 0 || needed[table] && failed < len(reads) {
				t.Errorf("%d of %d queries say so: %v", failed, len(reads), reads)
			}
			if !needed[table] {
				return
			}
			_, add := api.Add(ctx, transactions.Draft{ID: "new", Amount: size(1), Payee: "x", CategoryID: "fun", AccountID: "checking", Day: day(1)})
			_, remove := api.Remove(ctx, ids)
			_, change := api.Accept(ctx, ids[2:])
			for _, err := range []error{add, remove, change} {
				if err == nil {
					t.Error("saved with a damaged record")
				}
			}
			same(t, "nothing saved", f.Store.Dump(), before)
		})
	}
}
