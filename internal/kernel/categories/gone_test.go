// SPDX-License-Identifier: MIT

package categories_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func seedGoneRefs(t *testing.T, f *kerneltest.Fixture) {
	t.Helper()
	kerneltest.Seed(t, f, kernel.Workflows, workflow.Workflow{
		ID: "wf1", Name: "Auto file", Actions: []workflow.Action{{Kind: "setCategory", CategoryID: "gone-wf"}},
	})
	for _, v := range []struct{ table, name, value string }{
		{"settingskv", "cashflux:prefs", `{"budgetIncomeCategoryIds":["pay","gone-inc"]}`},
		{"appkv", "regularSpendOverrides.v1", `{"essentialCategoryIds":["shop","gone-ess","gone-ess2"]}`},
		{"appkv", "cashflux:txntemplates", `{"items":[{"id":"t1","name":"Lunch","categoryId":"gone-fav"}]}`},
		{"settingskv", "cashflux:saved-txn-views", `{"v1":"{\"id\":\"v1\",\"name\":\"Old\",\"criteria\":{\"category\":\"gone-flt\"}}"}`},
		{"settingskv", "cashflux:subs-detect-prefs", `{"ignoredCategoryIds":["shop","gone-ign"]}`},
	} {
		f.Store.Write(t, v.table, v.name, v.value)
	}
}

func TestMissingFindsAndRepairsOnlyWhatIsCertainWithExactUndo(t *testing.T) {
	f, api := household(t)
	seedGoneRefs(t, f)

	found, err := api.Missing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	wantIDs := []string{"gone-ess", "gone-ess2", "gone-fav", "gone-flt", "gone-ign", "gone-inc", "gone-wf"}
	var gotIDs []string
	repairable := map[string]bool{}
	for _, ref := range found {
		gotIDs = append(gotIDs, ref.CategoryID)
		if ref.Repairable {
			repairable[ref.CategoryID] = true
		}
	}
	slices.Sort(gotIDs)
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("missing ids = %v, want %v", gotIDs, wantIDs)
	}
	if len(repairable) != 3 || !repairable["gone-ess"] || !repairable["gone-ess2"] || !repairable["gone-ign"] {
		t.Fatalf("repairable = %v, want only gone-ess, gone-ess2 and gone-ign", repairable)
	}

	repaired, err := api.RepairMissing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if repaired.Removed != 3 || len(repaired.Remaining) != 4 {
		t.Fatalf("repaired = %+v, want 3 removed and 4 remaining", repaired)
	}
	if len(naming(f, "gone-ess")) != 0 || len(naming(f, "gone-ess2")) != 0 || len(naming(f, "gone-ign")) != 0 {
		t.Fatalf("repaired ids still present: ess=%v ess2=%v ign=%v", naming(f, "gone-ess"), naming(f, "gone-ess2"), naming(f, "gone-ign"))
	}
	// Surviving category ids stay intact, and uncertain gone ids stay untouched.
	for _, kept := range []string{"pay", "shop", "gone-inc", "gone-fav", "gone-wf", "gone-flt"} {
		if len(naming(f, kept)) == 0 {
			t.Errorf("expected %q to remain stored", kept)
		}
	}

	// Running it twice changes nothing.
	again, err := api.RepairMissing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if again.Removed != 0 || len(again.Remaining) != 4 {
		t.Fatalf("second repair = %+v, want 0 removed and 4 remaining", again)
	}

	// One exact undo restores all removed ids.
	must[kernel.Receipt](t)(f.Undo(t.Context(), repaired.Receipt))
	if len(naming(f, "gone-ess")) == 0 || len(naming(f, "gone-ess2")) == 0 || len(naming(f, "gone-ign")) == 0 {
		t.Fatalf("undo did not restore removed ids: ess=%v ess2=%v ign=%v", naming(f, "gone-ess"), naming(f, "gone-ess2"), naming(f, "gone-ign"))
	}
}

func TestRepairMissingLeavesEssentialReferencedByTransaction(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
	})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "old-tx", AccountID: "checking", CategoryID: "gone-used",
		Date: today, Amount: money.New(-1000, "USD"),
	})
	f.Store.Write(t, "appkv", "regularSpendOverrides.v1", `{"essentialCategoryIds":["gone-used"]}`)

	found, err := api.Missing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var essRef, txRef *categories.MissingRef
	for i := range found {
		if found[i].CategoryID == "gone-used" && found[i].Kind == categories.UsedByEssentials {
			essRef = &found[i]
		}
		if found[i].CategoryID == "gone-used" && found[i].Kind == categories.UsedByTransactions {
			txRef = &found[i]
		}
	}
	if essRef == nil || essRef.Repairable {
		t.Fatalf("found = %+v, want gone-used essential as non-repairable while referenced by transaction", found)
	}
	if txRef == nil || !txRef.Repairable || txRef.Count != 1 {
		t.Fatalf("found = %+v, want gone-used transaction as repairable with count=1", found)
	}
	repaired, err := api.RepairMissing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if repaired.Removed != 1 || len(repaired.Remaining) != 1 || repaired.Remaining[0].Kind != categories.UsedByEssentials {
		t.Fatalf("repaired = %+v, want 1 transaction ref repaired and 1 essential remaining", repaired)
	}
	if raw := strings.Join(naming(f, "gone-used"), ","); !strings.Contains(raw, "regularSpendOverrides.v1") {
		t.Fatalf("gone-used should remain in essentials on first pass: %s", raw)
	}
}

func TestMissingFindsAndRepairsOrphanedTransactionsAndSplits(t *testing.T) {
	f, api := household(t)
	f.Broken("seeds an orphaned category on a split transaction to test repair and undo", integrity.CheckSplitCategory)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
	})
	f.Store.Write(t, "appkv", "cashflux:category-merges", `{"gone-merged":"shop"}`)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{
			ID: "tx-merged", AccountID: "checking", CategoryID: "gone-merged",
			Date: today, Amount: money.New(-1200, "USD"),
		},
		domain.Transaction{
			ID: "tx-deleted", AccountID: "checking", CategoryID: "gone-deleted",
			Date: today, Amount: money.New(-800, "USD"),
			Splits: []domain.CategorySplit{
				{CategoryID: "gone-merged", Amount: money.New(-500, "USD")},
				{CategoryID: "gone-deleted", Amount: money.New(-300, "USD")},
			},
		},
	)

	found, err := api.Missing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 2 {
		t.Fatalf("Missing() = %+v, want 2 orphaned transaction category refs", found)
	}
	for _, ref := range found {
		if ref.Kind != categories.UsedByTransactions || !ref.Repairable {
			t.Fatalf("unexpected ref %+v", ref)
		}
	}

	repaired, err := api.RepairMissing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if repaired.Removed != 2 || len(repaired.Remaining) != 0 {
		t.Fatalf("repaired = %+v, want 2 removed and 0 remaining", repaired)
	}
	for _, tx := range kerneltest.All(t, f, kernel.Transactions) {
		switch tx.ID {
		case "tx-merged":
			if tx.CategoryID != "shop" {
				t.Errorf("tx-merged CategoryID = %q, want shop", tx.CategoryID)
			}
		case "tx-deleted":
			if tx.CategoryID != "" || tx.Splits[0].CategoryID != "shop" || tx.Splits[1].CategoryID != "" {
				t.Errorf("tx-deleted = %+v, want cat=\"\" splits=[shop, \"\"]", tx)
			}
		}
	}
	// Exact undo restores the orphaned references.
	must[kernel.Receipt](t)(f.Undo(t.Context(), repaired.Receipt))
	if foundAfterUndo, err := api.Missing(t.Context()); err != nil || len(foundAfterUndo) != 2 {
		t.Fatalf("after undo Missing() = (%+v, %v), want 2", foundAfterUndo, err)
	}
}

func TestRepairMissingDoesNotPutCategoryBackOnSplitOrTransfer(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "savings", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
	)
	f.Store.Write(t, "appkv", "cashflux:category-merges", `{"gone-merged":"shop","gone-income":"pay"}`)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{
			ID: "tx-split-merged", AccountID: "checking", CategoryID: "gone-merged",
			Date: today, Amount: money.New(-800, "USD"),
			Splits: []domain.CategorySplit{
				{CategoryID: "gone-merged", Amount: money.New(-500, "USD")},
				{CategoryID: "gone-income", Amount: money.New(-300, "USD")},
			},
		},
		domain.Transaction{
			ID: "tx-xf-out", AccountID: "checking", TransferAccountID: "savings", TransferGroupID: "g1",
			CategoryID: "gone-merged", Date: today, Amount: money.New(-1000, "USD"),
		},
		domain.Transaction{
			ID: "tx-xf-in", AccountID: "savings", TransferAccountID: "checking", TransferGroupID: "g1",
			Date: today, Amount: money.New(1000, "USD"),
		},
	)

	if _, err := api.RepairMissing(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, tx := range kerneltest.All(t, f, kernel.Transactions) {
		switch tx.ID {
		case "tx-split-merged":
			if tx.CategoryID != "" || tx.Splits[0].CategoryID != "shop" || tx.Splits[1].CategoryID != "" {
				t.Errorf("tx-split-merged = %+v, want empty CategoryID and splits=[shop, \"\"]", tx)
			}
		case "tx-xf-out":
			if tx.CategoryID != "" {
				t.Errorf("tx-xf-out CategoryID = %q, want empty", tx.CategoryID)
			}
		}
	}
}

// A repair starts over when another tab saved something meanwhile. It says what it did in the end, not twice.
func TestARepairThatStartsOverCountsOnce(t *testing.T) {
	f, api := household(t)
	seedGoneRefs(t, f)
	f.Store.BeforeCommit(func() { f.Store.Write(t, "appkv", "another-tab", "1") })
	repaired, err := api.RepairMissing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if repaired.Removed != 3 || len(repaired.Remaining) != 4 {
		t.Errorf("%d removed and %d remaining, want 3 and 4", repaired.Removed, len(repaired.Remaining))
	}
}
