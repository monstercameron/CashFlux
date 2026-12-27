// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
	enginerules "github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// moneyBackHome has Salary and Bonus for income, Misc with Odds in it and Shopping for spending, and
// payments that are money back, or can become it.
func moneyBackHome(t *testing.T) (*appstate.App, *Host) {
	t.Helper()
	app, h := emptyHost(t)
	app.SetClock(func() time.Time { return time.Date(2026, time.March, 18, 12, 0, 0, 0, time.UTC) })
	usd := func(n int64) money.Money { return money.New(n, "USD") }
	on := func(day int) time.Time { return time.Date(2026, time.March, day, 0, 0, 0, 0, time.UTC) }
	settings := app.Settings()
	settings.BaseCurrency = "USD"
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	seed := kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		var failed []error
		put := func(err error) { failed = append(failed, err) }
		put(kernel.Put(tx, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(5000_00)}))
		for _, c := range []domain.Category{
			{ID: "sal", Name: "Salary", Kind: domain.KindIncome}, {ID: "bonus", Name: "Bonus", Kind: domain.KindIncome},
			{ID: "misc", Name: "Misc", Kind: domain.KindExpense}, {ID: "odds", Name: "Odds", Kind: domain.KindExpense, ParentID: "misc"},
			{ID: "shop", Name: "Shopping", Kind: domain.KindExpense},
		} {
			put(kernel.Put(tx, kernel.Categories, c))
		}
		for _, p := range []domain.Transaction{
			{ID: "dup1", Date: on(10), Payee: "Acme", Amount: usd(100_00), MoneyBack: true},
			{ID: "dup2", Date: on(10), Payee: "Acme", Amount: usd(100_00), CategoryID: "sal"},
			{ID: "rule", Date: on(12), Payee: "BonusCo", Amount: usd(50_00), MoneyBack: true},
			{ID: "misc", Date: on(14), Payee: "Store", Amount: usd(40_00), MoneyBack: true, CategoryID: "misc"},
			{ID: "parts", Date: on(15), Payee: "Mall", Amount: usd(30_00), MoneyBack: true, Splits: []domain.CategorySplit{
				{CategoryID: "odds", Amount: usd(20_00)}, {CategoryID: "shop", Amount: usd(10_00)}}},
			{ID: "pay", Date: on(16), Payee: "Job", Amount: usd(70_00), CategoryID: "sal"},
		} {
			p.AccountID, p.Desc = "chk", p.Payee
			put(kernel.Put(tx, kernel.Transactions, p))
		}
		put(kernel.Put(tx, kernel.Rules, enginerules.Rule{ID: "r", Match: "BonusCo", SetCategoryID: "sal"}))
		return errors.Join(failed...)
	}}
	if _, err := h.Kernel.Do(t.Context(), seed); err != nil {
		t.Fatal(err)
	}
	return app, h
}

func paymentOf(t *testing.T, h *Host, id string) domain.Transaction {
	t.Helper()
	out, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (domain.Transaction, error) { return kernel.Require(r, kernel.Transactions, id) })
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// noMoneyBackUnderIncome checks every record, and that Reports has no spending under a category for income.
func noMoneyBackUnderIncome(t *testing.T, h *Host, when string) {
	t.Helper()
	type found struct {
		income map[string]bool
		all    []domain.Transaction
	}
	got, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (found, error) {
		list, err := kernel.List(r, kernel.Categories)
		if err != nil {
			return found{}, err
		}
		out := found{income: map[string]bool{}}
		for _, c := range list {
			out.income[c.ID] = c.Kind == domain.KindIncome
		}
		out.all, err = kernel.List(r, kernel.Transactions)
		return out, err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range got.all {
		if p.IsMoneyBack() && (got.income[p.CategoryID] || slices.ContainsFunc(p.Splits, func(line domain.CategorySplit) bool { return got.income[line.CategoryID] })) {
			t.Errorf("%s: %s is money back under income: %q %+v", when, p.ID, p.CategoryID, p.Splits)
		}
	}
	page, err := h.Reports.Page(t.Context(), reports.View{Time: reports.Time{Kind: reports.Month, From: time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)}})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range page.Went.Lines {
		if got.income[line.ID] {
			t.Errorf("%s: Reports has %v spent under %s, which is for income", when, line.Amount, line.Name)
		}
	}
}

func refTo(t *testing.T, h *Host, id string) transactions.Ref {
	t.Helper()
	refs, err := h.Transactions.Refs(t.Context(), []string{id})
	if err != nil || len(refs) != 1 {
		t.Fatalf("%s: %v, %v", id, refs, err)
	}
	return refs[0]
}

func asIncome(ctx context.Context, h *Host, id string) (kernel.Receipt, error) {
	form, err := h.Categories.Form(ctx, id, "")
	if err != nil {
		return kernel.Receipt{}, err
	}
	form.Draft.Kind = categories.Income
	return h.Categories.Edit(ctx, form.Draft)
}

// Money back lowers the spending of its category, so under Salary it would show as negative spending there.
// Whatever puts one into a category for income, the category comes off again in the same step, the person is
// told, and Undo, Redo and opening the household anew give exactly what there was.
func TestMoneyBackIsNeverUnderIncome(t *testing.T) {
	merge := func(t *testing.T, h *Host, right string) (kernel.Receipt, error) {
		page, err := h.Duplicates.Page(t.Context(), duplicates.View{})
		if err != nil {
			return kernel.Receipt{}, err
		}
		var group []duplicates.Entry
		for _, e := range slices.Concat(page.Likely, page.Unclear)[0].Entries {
			group = append(group, duplicates.Entry{TransactionID: e.TransactionID, Stamp: e.Stamp})
		}
		return h.Duplicates.Merge(t.Context(), duplicates.Merge{Group: group, TickedIDs: []string{"dup1", "dup2"}, Right: map[duplicates.Field]string{duplicates.FieldCategory: right}})
	}
	const nothing, one, several = "", transactions.NoticeMoneyBack, transactions.NoticeMoneyBacks
	for name, way := range map[string]struct {
		do     func(t *testing.T, h *Host) (kernel.Receipt, error)
		notice string
	}{
		"merging copies": {func(t *testing.T, h *Host) (kernel.Receipt, error) { return merge(t, h, "dup2") }, one},
		"going over old payments by a rule": {func(t *testing.T, h *Host) (kernel.Receipt, error) {
			return h.Rules.FilePast(t.Context(), rules.Past{RuleID: "r", How: rules.Fill})
		}, nothing},
		"replacing by a rule": {func(t *testing.T, h *Host) (kernel.Receipt, error) {
			return h.Rules.FilePast(t.Context(), rules.Past{RuleID: "r", How: rules.Change})
		}, nothing},
		"a category that becomes one for income, with what is in it": {func(t *testing.T, h *Host) (kernel.Receipt, error) {
			return asIncome(t.Context(), h, "misc")
		}, several},
		"marking a payment": {func(t *testing.T, h *Host) (kernel.Receipt, error) {
			return h.Transactions.SetMoneyBack(t.Context(), refTo(t, h, "pay"), true)
		}, nothing},
		"a new payment from a file, the assistant or an older app": {func(t *testing.T, h *Host) (kernel.Receipt, error) {
			return h.Kernel.Do(t.Context(), kernel.Command{Name: "test.add", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				p := domain.Transaction{ID: "new", AccountID: "chk", Date: tx.Today(), Payee: "New", Desc: "New", Amount: money.New(900, "USD"), CategoryID: "sal", MoneyBack: true}
				split := p
				split.ID, split.CategoryID = "new-parts", ""
				split.Splits = []domain.CategorySplit{{CategoryID: "bonus", Amount: money.New(500, "USD")}, {CategoryID: "shop", Amount: money.New(400, "USD")}}
				return errors.Join(kernel.Create(tx, kernel.Transactions, p), kernel.Create(tx, kernel.Transactions, split))
			}})
		}, several},
	} {
		t.Run(name, func(t *testing.T) {
			app, h := moneyBackHome(t)
			before := dumpNonHistoryTables(t, t.Context(), app)
			receipt, err := way.do(t, h)
			if err != nil {
				t.Fatal(err)
			}
			noMoneyBackUnderIncome(t, h, name)
			var codes []string
			for _, n := range receipt.Notices {
				codes = append(codes, n.Code)
			}
			if way.notice != nothing && !slices.Contains(codes, way.notice) || way.notice == nothing && len(codes) > 0 {
				t.Errorf("the person is told %q, want %q", codes, way.notice)
			}
			if receipt.Changed() {
				assertUndoRedoAndReload(t, t.Context(), app, h, name, before, receipt)
			}
			noMoneyBackUnderIncome(t, h, name+", undone and done again")
		})
	}
}

// Commands that ask for a category refuse one for income.
func TestMoneyBackRefusesAnIncomeCategoryThatIsChosen(t *testing.T) {
	_, h := moneyBackHome(t)
	sal := "sal"
	receipt, err := h.Transactions.Change(t.Context(), transactions.Change{Transactions: []transactions.Ref{refTo(t, h, "misc")}, CategoryID: &sal})
	if err != nil || receipt.Changed() {
		t.Errorf("bulk change: %v, %+v", err, receipt.Changes)
	}
	if _, err := h.Transactions.Categorize(t.Context(), transactions.Categorized{Transactions: []transactions.Ref{refTo(t, h, "misc")}, CategoryID: sal}); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("filing: %v", err)
	}
	if p := paymentOf(t, h, "misc"); p.CategoryID != "misc" {
		t.Errorf("it is under %q", p.CategoryID)
	}
}

// A category that is changed to income by mistake and back again has its money back as before.
func TestMoneyBackReturnsWhenTheCategoryIsForSpendingAgain(t *testing.T) {
	app, h := moneyBackHome(t)
	before := dumpNonHistoryTables(t, t.Context(), app)[kernel.Transactions.Table()]
	if _, err := asIncome(t.Context(), h, "misc"); err != nil {
		t.Fatal(err)
	}
	form, err := h.Categories.Form(t.Context(), "misc", "")
	if err != nil {
		t.Fatal(err)
	}
	form.Draft.Kind = categories.Spending
	if _, err := h.Categories.Edit(t.Context(), form.Draft); err != nil {
		t.Fatal(err)
	}
	if after := dumpNonHistoryTables(t, t.Context(), app)[kernel.Transactions.Table()]; string(after) != string(before) {
		t.Errorf("payments\n%s\nwant\n%s", after, before)
	}
}

// A workflow that files new payments leaves money back alone and says why.
func TestAWorkflowDoesNotFileMoneyBackUnderIncome(t *testing.T) {
	app, _ := moneyBackHome(t)
	flow := automation("file", workflow.TriggerTxnAdded)
	flow.Actions = []workflow.Action{{Kind: workflow.ActionSetCategory, CategoryID: "sal"}}
	h := automationHost(t, app, flow)
	receipt, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.add", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{ID: "new", AccountID: "chk", Date: tx.Today(), Payee: "New", Desc: "New", Amount: money.New(900, "USD"), CategoryID: "shop", MoneyBack: true})
	}})
	if err != nil {
		t.Fatal(err)
	}
	if p := paymentOf(t, h, "new"); p.CategoryID != "shop" {
		t.Errorf("it is under %q, want Shopping (%+v)", p.CategoryID, receipt.Notices)
	}
	if got := outcome(t, h); !slices.ContainsFunc(got, func(line string) bool {
		return line == string(workflow.ActionSetCategory)+" "+string(workflow.EffectSkipped)+" "+workflows.ProblemMoneyBack
	}) {
		t.Errorf("the run says %q", got)
	}
}

// Undo gives exactly what there was, so it is refused where that would be money back under income: the
// category became one for income in the meantime.
func TestUndoPutsNoMoneyBackUnderIncome(t *testing.T) {
	app, h := moneyBackHome(t)
	shop := "shop"
	moved, err := h.Transactions.Change(t.Context(), transactions.Change{Transactions: []transactions.Ref{refTo(t, h, "misc")}, CategoryID: &shop})
	if err != nil {
		t.Fatal(err)
	}
	turned, err := asIncome(t.Context(), h, "misc")
	if err != nil {
		t.Fatal(err)
	}
	now := dumpNonHistoryTables(t, t.Context(), app)
	var invalid *kernel.InvalidError
	if _, err := h.Kernel.Undo(t.Context(), moved); !errors.As(err, &invalid) || invalid.Problems[0].Code != transactions.ProblemMoneyBackIncome {
		t.Errorf("undo: %v", err)
	}
	assertTablesEqual(t, "after the refusal", now, dumpNonHistoryTables(t, t.Context(), app))
	if _, err := h.Kernel.Undo(t.Context(), turned); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Kernel.Undo(t.Context(), moved); err != nil {
		t.Errorf("undo once the category is for spending again: %v", err)
	}
	if p := paymentOf(t, h, "misc"); p.CategoryID != "misc" {
		t.Errorf("it is under %q", p.CategoryID)
	}
}

// What was taken off follows a merge of categories, so that it comes back under the one that took over.
func TestWhatWasTakenOffMoneyBackFollowsAMerge(t *testing.T) {
	app, h := moneyBackHome(t)
	if _, err := h.Transactions.SetMoneyBack(t.Context(), refTo(t, h, "pay"), true); err != nil {
		t.Fatal(err)
	}
	before := dumpNonHistoryTables(t, t.Context(), app)
	form, err := h.Categories.Form(t.Context(), "sal", "")
	if err != nil {
		t.Fatal(err)
	}
	merged, err := h.Categories.Merge(t.Context(), categories.Merge{FromID: "sal", Stamp: form.Draft.Stamp, Into: categories.MergeTarget{ID: "bonus"}})
	if err != nil {
		t.Fatal(err)
	}
	assertUndoRedoAndReload(t, t.Context(), app, h, "merge of categories", before, merged.Receipt)
	if _, err := h.Transactions.SetMoneyBack(t.Context(), refTo(t, h, "pay"), false); err != nil {
		t.Fatal(err)
	}
	if p := paymentOf(t, h, "pay"); p.CategoryID != "bonus" {
		t.Errorf("without the mark it is under %q, want Bonus", p.CategoryID)
	}
}
