// SPDX-License-Identifier: MIT

package transactions_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
	"github.com/monstercameron/CashFlux/internal/rules"
)

func TestAPersonHasToChooseACategory(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "check", AccountID: "checking", Date: day(1), Amount: usd(5_00), BalanceCheckpointAt: day(1), Desc: "Balance"},
		domain.Transaction{ID: "reconcile-adjust-1", AccountID: "checking", Date: day(1), Amount: usd(-5_00), Desc: "Matched", Reviewed: true})
	category := refused(t, transactions.ProblemCategory)
	draft := transactions.Draft{ID: "new", Amount: size(5_00), Payee: "Kiosk", AccountID: "checking", Day: day(17)}
	before := f.Store.Dump()
	category(api.Add(t.Context(), draft))
	category(api.AddLine(t.Context(), "new", "5 kiosk", false))
	draft.ComesIn = true // money that comes in is no exception
	category(api.Add(t.Context(), draft))
	for _, id := range []string{"mystery", "whole-1"} {
		edit := form(t, api, id).Edit
		edit.CategoryID = ""
		category(api.Edit(t.Context(), edit))
	}
	for _, id := range []string{"", "gone"} {
		category(api.Change(t.Context(), transactions.Change{Transactions: refs(t, api, "shoes", "out"), CategoryID: &id}))
	}
	category(api.Accept(t.Context(), refs(t, api, "shoes", "mystery")))
	same(t, "nothing saved", f.Store.Dump(), before)

	// Neither a transfer nor a correction needs one, and what waits can be changed in every other way.
	for _, id := range []string{"out", "check", "reconcile-adjust-1"} {
		edit := form(t, api, id).Edit
		edit.Note = "seen"
		done(t)(api.Edit(t.Context(), edit))
	}
	yes := true
	done(t)(api.Change(t.Context(), transactions.Change{Transactions: refs(t, api, "mystery", "out", "check"), Cleared: &yes, AddTags: []string{"new"}}))
	same(t, "changed", record(t, f, kernel.Transactions, "mystery").Cleared, true)
}

// A split of which a category was deleted elsewhere waits, and it is not enough to say that it looks right.
func TestAPartWithoutACategoryWaits(t *testing.T) {
	f, api := household(t)
	split := spent("gone-part", "Market", "", day(15), 50_00)
	split.Splits = []domain.CategorySplit{{CategoryID: "groceries", Amount: usd(-30_00)}, {CategoryID: "gone", Amount: usd(-20_00)}}
	kerneltest.Seed(t, f, kernel.Transactions, split)
	found := false
	for _, tier := range review(t, api, everything).Tiers {
		for _, m := range tier.Merchants {
			if m.Transactions[0].ID == "gone-part" {
				found = true
				same(t, "why", []any{tier.Kind, m.Unfiled, m.Unbalanced, m.Unpaired}, []any{transactions.TierBroken, true, false, false})
			}
		}
	}
	same(t, "in the review", found, true)
	refused(t, transactions.ProblemCategory)(api.Accept(t.Context(), refs(t, api, "gone-part")))
	form := splitForm(t, api, "gone-part").Split
	form.Lines[1].CategoryID = "fun"
	done(t)(api.Split(t.Context(), form))
	details, err := api.Transaction(t.Context(), "gone-part")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "waits", []any{details.Waiting, details.NoCategory}, []any{false, false})
}

// Review and the count on Home agree that a correction waits only when it is tagged.
func TestACorrectionWaitsOnlyWhenItIsTagged(t *testing.T) {
	f, api := household(t)
	count := func() [2]int {
		return [2]int{review(t, api, everything).Count, reviewqueue.Count(kerneltest.All(t, f, kernel.Transactions))}
	}
	before := count()
	stated := domain.Transaction{ID: "stated", AccountID: "checking", Date: day(1), Amount: usd(5_00), BalanceCheckpointAt: day(1), Desc: "Balance"}
	matched := domain.Transaction{ID: "reconcile-adjust-1", AccountID: "checking", Date: day(1), Amount: usd(-5_00), Desc: "Matched"}
	kerneltest.Seed(t, f, kernel.Transactions, stated, matched)
	same(t, "untagged", count(), before)
	stated.ID, stated.Tags, matched.ID, matched.Tags = "stated-2", []string{reviewqueue.ReviewTag}, "reconcile-adjust-2", []string{reviewqueue.ReviewTag}
	kerneltest.Seed(t, f, kernel.Transactions, stated, matched)
	same(t, "tagged", count(), [2]int{before[0] + 2, before[1] + 2})
	done(t)(api.Accept(t.Context(), refs(t, api, "stated-2", "reconcile-adjust-2")))
	same(t, "looked at", review(t, api, everything).Count, before[0])
}

// What arrives by itself is kept without a category, and waits.
func TestWhatArrivesIsNeverRefused(t *testing.T) {
	for _, kind := range []kernel.CauseKind{kernel.CauseImport, kernel.CauseAssistant, kernel.CauseWorkflow, kernel.CauseRule} {
		f, api := household(t)
		waiting := review(t, api, everything).Count
		ctx := kernel.Through(t.Context(), kernel.Cause{Kind: kind, ID: "x"})
		done(t)(api.Add(ctx, transactions.Draft{ID: "new", Amount: size(5_00), Payee: "Kiosk", AccountID: "checking", Day: day(17)}))
		got := record(t, f, kernel.Transactions, "new")
		same(t, string(kind), []any{got.Amount, got.CategoryID, review(t, api, everything).Count}, []any{usd(-5_00), "", waiting + 1})
	}
}

// Sure is a rule of the household, or a payee that somebody filed three times, always in one category.
func TestSure(t *testing.T) {
	filed := func(source domain.TxnSource, reviewed bool, categories ...string) []domain.Transaction {
		var out []domain.Transaction
		for i, category := range categories {
			x := spent(fmt.Sprintf("kiosk-%s-%t-%d", source, reviewed, i), "Kiosk", category, day(i+1), 5_00)
			x.Source, x.Reviewed = source, reviewed
			out = append(out, x)
		}
		return out
	}
	typed, looked, imported := filed(domain.TxnSourceManual, true, "fun", "fun", "fun"), filed(domain.TxnSourceImported, true, "fun", "fun", "fun"), filed(domain.TxnSourceImported, false, "fun", "fun", "fun")
	for name, test := range map[string]struct {
		before []domain.Transaction
		rule   bool
		sure   bool
	}{
		"nothing is known":            {},
		"typed three times":           {before: typed, sure: true},
		"looked at three times":       {before: looked, sure: true},
		"typed, filled in by the app": {before: filed(domain.TxnSourceManual, false, "fun", "fun", "fun")},
		"only twice":                  {before: typed[:2]},
		"three from a file":           {before: imported},
		"two of five by a person":     {before: append(typed[:2:2], imported...)},
		"once somewhere else":         {before: append(typed[:3:3], spent("other", "Kiosk", "food", day(9), 5_00))},
		"a rule":                      {rule: true, sure: true},
		"a rule against what was":     {before: append(typed[:2:2], spent("other", "Kiosk", "food", day(9), 5_00)), rule: true, sure: true},
		"money back is another habit": {before: []domain.Transaction{spent("back-1", "Kiosk", "pay", day(1), -5_00), spent("back-2", "Kiosk", "pay", day(2), -5_00), spent("back-3", "Kiosk", "pay", day(3), -5_00)}},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := household(t)
			kerneltest.Seed(t, f, kernel.Transactions, append(test.before[:len(test.before):len(test.before)], spent("now", "Kiosk", "", day(17), 5_00))...)
			if test.rule {
				kerneltest.Seed(t, f, kernel.Rules, rules.Rule{ID: "r", Match: "Kiosk", SetCategoryID: "fun"})
			}
			suggested := filing(t, api, "now", transactions.View{}).Suggested
			same(t, "sure", suggested != nil && suggested.Sure, test.sure)
			_, err := api.Add(t.Context(), transactions.Draft{ID: "new", Amount: size(5_00), Payee: "Kiosk", AccountID: "checking", Day: day(17)})
			if test.sure {
				same(t, "added", []any{err, record(t, f, kernel.Transactions, "new").CategoryID}, []any{nil, "fun"})
			} else {
				same(t, "refused", codes(t, err), []string{transactions.ProblemCategory})
			}
		})
	}
}

// What the assistant files is no habit of the person, however often it does.
func TestTheAssistantMakesNothingSure(t *testing.T) {
	f, api := household(t)
	for i := range 3 {
		kerneltest.Seed(t, f, kernel.Transactions, spent(fmt.Sprintf("kiosk-%d", i), "Kiosk", "", day(i+1), 5_00))
	}
	kerneltest.Seed(t, f, kernel.Transactions, spent("now", "Kiosk", "", day(17), 5_00))
	sure := func() bool {
		suggested := filing(t, api, "now", transactions.View{}).Suggested
		return suggested != nil && suggested.Sure
	}
	ids := []string{"kiosk-0", "kiosk-1", "kiosk-2"}
	assistant := kernel.Through(t.Context(), kernel.Cause{Kind: kernel.CauseAssistant, ID: "x"})
	done(t)(api.Categorize(assistant, transactions.Categorized{Transactions: refs(t, api, ids...), CategoryID: "fun"}))
	same(t, "filed by the assistant", []any{record(t, f, kernel.Transactions, "kiosk-0").CategoryID, sure()}, []any{"fun", false})
	done(t)(api.Accept(t.Context(), refs(t, api, ids...)))
	same(t, "confirmed by a person", sure(), true)
}

// A category that somebody chose in the form counts as chosen, and saving the form for something else does not.
func TestEditSaysWhoChoseTheCategory(t *testing.T) {
	f, api := household(t)
	bank := spent("bank", "Kiosk", "fun", day(3), 5_00)
	bank.Source, bank.Reviewed = domain.TxnSourceImported, false
	kerneltest.Seed(t, f, kernel.Transactions, bank)
	edit := form(t, api, "bank").Edit
	edit.Note = "with Sam"
	done(t)(api.Edit(t.Context(), edit))
	same(t, "another note", record(t, f, kernel.Transactions, "bank").Reviewed, false)
	edit = form(t, api, "bank").Edit
	edit.CategoryID = "food"
	done(t)(api.Edit(t.Context(), edit))
	same(t, "another category", record(t, f, kernel.Transactions, "bank").Reviewed, true)
}

func TestEveryPartNeedsACategory(t *testing.T) {
	f, api := household(t)
	old := spent("old-split", "Costco", "", day(5), 30_00)
	old.Splits = []domain.CategorySplit{{Amount: usd(-10_00)}, {CategoryID: "gone", Amount: usd(-10_00)}, {CategoryID: "fun", Amount: usd(-10_00)}}
	kerneltest.Seed(t, f, kernel.Transactions, old)
	open := splitForm(t, api, "old-split")
	refused(t, transactions.ProblemCategory, transactions.ProblemCategory)(api.Split(t.Context(), open.Split))
	open.Split.Lines = nil
	done(t)(api.Split(t.Context(), open.Split))
	same(t, "in one piece", record(t, f, kernel.Transactions, "old-split").CategoryID, "fun")
}

// Ending a transfer moves no money: both payments wait for a category, and Undo makes them one transfer again.
func TestEndingATransferMovesNoMoney(t *testing.T) {
	f, api := household(t)
	balances := func() map[string]int64 {
		out := map[string]int64{}
		for _, x := range kerneltest.All(t, f, kernel.Transactions) {
			out[x.AccountID] += x.Amount.Amount
		}
		return out
	}
	before, all, waiting := balances(), f.Store.Dump(), review(t, api, everything).Count
	receipt := done(t)(api.EndTransfer(t.Context(), refs(t, api, "out")[0]))
	same(t, "balances", balances(), before)
	same(t, "both wait", review(t, api, everything).Count, waiting+2)
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	same(t, "undone", f.Store.Dump(), all)

	// What is no transfer stays as it is, with its category.
	same(t, "a payment", done(t)(api.EndTransfer(t.Context(), refs(t, api, "shoes")[0])).Changed(), false)
	same(t, "its category", record(t, f, kernel.Transactions, "shoes").CategoryID, "fun")
}

// lacks says in the words of the rule which records need a category.
func lacks(t domain.Transaction) bool {
	known := []string{"food", "groceries", "fun", "pay"}
	if t.IsTransfer() || t.IsBalanceCheckpoint() {
		return false
	}
	if t.HasSplits() {
		return slices.ContainsFunc(t.Splits, func(part domain.CategorySplit) bool { return !slices.Contains(known, part.CategoryID) })
	}
	return !slices.Contains(known, t.CategoryID)
}

// Whatever a person does, in whatever order, no payment ends up without a category that had one or is new.
// Only the two sides of a transfer that is ended begin without.
func TestNoCommandLeavesAPaymentWithoutACategory(t *testing.T) {
	r := rand.New(rand.NewPCG(305, 1))
	did, turnedDown := map[string]int{}, map[string]int{}
	for house := range 12 {
		f, api := household(t)
		kerneltest.Seed(t, f, kernel.Transactions, randomRows(r)...)
		for step := range 120 {
			before := map[string]domain.Transaction{}
			var ids []string
			for _, x := range kerneltest.All(t, f, kernel.Transactions) {
				if before[x.ID] = x; x.ID != "lone" { // the household is said to have one transfer without its other side
					ids = append(ids, x.ID)
				}
			}
			name, receipt, err := randomCommand(t, r, api, fmt.Sprintf("new-%d-%d", house, step), ids)
			if invalid := (*kernel.InvalidError)(nil); errors.As(err, &invalid) {
				turnedDown[name]++
				continue
			}
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if receipt.Changed() {
				did[name]++
			}
			for _, x := range kerneltest.All(t, f, kernel.Transactions) {
				was, old := before[x.ID]
				if !lacks(x) || old && lacks(was) || name == "end a transfer" && was.IsTransfer() {
					continue
				}
				t.Fatalf("%s left %s without a category: %+v, before %+v", name, x.ID, x, was)
			}
		}
	}
	for _, name := range []string{"add", "line", "edit", "change", "split", "take the parts away", "file", "accept", "make a transfer", "end a transfer"} {
		if did[name] < 5 {
			t.Errorf("%s changed something only %d times", name, did[name])
		}
	}
	for _, name := range []string{"add", "line", "edit", "change", "split", "accept"} {
		if turnedDown[name] < 5 {
			t.Errorf("%s was refused only %d times", name, turnedDown[name])
		}
	}
}

// randomCommand does something a person can do with one or a few of the transactions.
func randomCommand(t *testing.T, r *rand.Rand, api transactions.API, id string, ids []string) (string, kernel.Receipt, error) {
	ctx, one := t.Context(), oneOf(r, ids...)
	name := oneOf(r, "add", "line", "edit", "change", "split", "take the parts away", "file", "accept", "make a transfer", "end a transfer", "later", "leave out")
	some := func() []transactions.Ref {
		var chosen []string
		for _, at := range r.Perm(len(ids))[:1+r.IntN(3)] {
			chosen = append(chosen, ids[at])
		}
		return refs(t, api, chosen...)
	}
	category := oneOf(r, "", "gone", "food", "groceries", "fun", "pay")
	var receipt kernel.Receipt
	var err error
	switch name {
	case "add":
		receipt, err = api.Add(ctx, transactions.Draft{ID: id, Amount: size(1 + r.Int64N(90_00)), ComesIn: sometimes(r, 4), CategoryID: category, AccountID: "checking", Day: day(17),
			Payee: oneOf(r, "", "Whole Foods", "Cafe Paris", "Employer 12", "Kiosk")})
	case "line":
		receipt, err = api.AddLine(ctx, id, oneOf(r, "4 kiosk", "12 whole foods", "30 salary from employer 12", "8 cafe paris yesterday", "5"), sometimes(r, 2))
	case "edit":
		edit := form(t, api, one).Edit
		if sometimes(r, 2) {
			edit.CategoryID = category
		}
		if sometimes(r, 4) {
			edit.ComesIn = !edit.ComesIn
		}
		edit.Note = id
		receipt, err = api.Edit(ctx, edit)
	case "change":
		change := transactions.Change{Transactions: some(), AddTags: []string{id}}
		if sometimes(r, 2) {
			change.CategoryID = &category
		}
		receipt, err = api.Change(ctx, change)
	case "split":
		split := splitForm(t, api, one).Split
		split.ByShare, split.Lines = true, nil
		for i := range 2 + r.IntN(2) {
			line := transactions.SplitLine{ID: fmt.Sprint(i), CategoryID: oneOf(r, "food", "groceries", "fun", "pay", "")}
			if i > 0 {
				line.Share = share(20_00)
			}
			split.Lines = append(split.Lines, line)
		}
		receipt, err = api.Split(ctx, split)
	case "take the parts away":
		receipt, err = api.Split(ctx, transactions.Split{Ref: refs(t, api, one)[0]})
	case "file":
		receipt, err = api.Categorize(ctx, transactions.Categorized{Transactions: some(), CategoryID: category})
	case "accept":
		receipt, err = api.Accept(ctx, some())
	case "make a transfer":
		receipt, err = api.MakeTransfer(ctx, transactions.Pairing{Transaction: refs(t, api, one)[0], NewID: id, AccountID: "savings"})
	case "end a transfer":
		receipt, err = api.EndTransfer(ctx, refs(t, api, one)[0])
	case "later":
		receipt, err = api.Snooze(ctx, some())
	default:
		receipt, err = api.SetLeftOut(ctx, refs(t, api, one)[0], sometimes(r, 2))
	}
	return name, receipt, err
}
