// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// imports reads and adds files with the lines of a bank.
type imports struct {
	*testing.T
	*kerneltest.Fixture
	api documents.API
}

func (i imports) read(id, lines string) documents.Review {
	i.Helper()
	file := documents.File{Name: id + ".csv", AccountID: "chk", Data: []byte("Date,Description,Amount\n" + lines)}
	if _, err := i.api.Read(i.Context(), id, file); err != nil {
		i.Fatal(err)
	}
	review, err := i.api.Review(i.Context(), id)
	if err != nil {
		i.Fatal(err)
	}
	return review
}

func (i imports) add(id, lines string) {
	i.Helper()
	if _, err := i.api.Add(i.Context(), id, i.read(id, lines).Stamp); err != nil {
		i.Fatal(err)
	}
}

const shopInMarch = "03/14/2026,SHOP,-12.00\n03/15/2026,CAFE,-3.00\n"

func TestALineThatWasMergedIsNotAddedAgain(t *testing.T) { // #617
	typed := typedIn("typed", 14)
	typed.Payee, typed.Desc = "", "Shop"
	f, copies := withCopies(t, domain.Account{OpeningBalance: money.New(100_00, "USD")})
	i := imports{t, f, documents.New(f.Kernel)}
	i.add("first", shopInMarch)
	kerneltest.Seed(t, f, kernel.Transactions, typed)
	mergeCopies(t, copies, "typed")
	for _, row := range kerneltest.All(t, f, kernel.Transactions) {
		if row.Amount.Amount == -12_00 && row.ID != "typed" {
			t.Errorf("the entry somebody typed in did not stay: %+v", row)
		}
	}
	if r := i.read("second", shopInMarch+"03/20/2026,NEW,-1.00\n"); r.Counts.New != 1 || r.Counts.Here != 2 {
		t.Errorf("the next file has %+v", r.Counts)
	}
}

func TestWhatAWorkflowDidToAnImportIsNoChange(t *testing.T) { // #805
	f, _ := withCopies(t, domain.Account{OpeningBalance: money.New(100_00, "USD")})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Workflows, workflow.Workflow{ID: "file", Name: "File purchases", Enabled: true,
		Trigger: workflow.Trigger{Kind: workflow.TriggerTxnAdded}, Actions: []workflow.Action{{Kind: workflow.ActionSetCategory, CategoryID: "food"}}})
	i := imports{t, f, documents.New(f.Kernel)}
	i.add("first", shopInMarch)
	rows := kerneltest.All(t, f, kernel.Transactions)
	if len(rows) != 2 || !slices.ContainsFunc(rows, func(row domain.Transaction) bool { return row.CategoryID == "food" }) {
		t.Fatalf("the workflow filed nothing: %+v", rows)
	}
	if _, err := i.api.TakeBack(t.Context(), "first", documents.ChangedAsk); err != nil {
		t.Fatal(err)
	}
	if rows := kerneltest.All(t, f, kernel.Transactions); len(rows) != 0 {
		t.Errorf("left are %+v", rows)
	}
}

func TestTakingAnImportBackLeavesNoLinkBehind(t *testing.T) { // #621
	f, _ := withCopies(t, domain.Account{OpeningBalance: money.New(100_00, "USD")}, typedIn("own", 10), typedIn("own2", 12))
	i := imports{t, f, documents.New(f.Kernel)}
	i.add("first", "03/14/2026,BOOKS,-20.00\n03/15/2026,GYM,-30.00\n")
	var added []string
	for _, row := range kerneltest.All(t, f, kernel.Transactions) {
		if row.Source == domain.TxnSourceImported {
			added = append(added, row.ID)
		}
	}
	kerneltest.Seed(t, f, kernel.Events, domain.Event{ID: "trip", Name: "Lisbon", Start: inMarch(1), End: inMarch(20)})
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.EventLink("trip", added[0], inMarch(15)), domain.EventLink("trip", "own", inMarch(15)),
		domain.TxnLink{ID: "order", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"own", "own2", added[1]}, CreatedAt: inMarch(15)})
	if _, err := i.api.TakeBack(t.Context(), "first", documents.ChangedAsk); err != nil {
		t.Fatal(err)
	}
	if rows := kerneltest.All(t, f, kernel.Transactions); len(rows) != 2 {
		t.Errorf("left are %+v", rows)
	}
	links := kerneltest.All(t, f, kernel.TxnLinks)
	if len(links) != 2 || links[0].Primary() != "own" || !slices.Equal(links[1].TxnIDs, []string{"own", "own2"}) {
		t.Errorf("links are %+v", links)
	}
}
