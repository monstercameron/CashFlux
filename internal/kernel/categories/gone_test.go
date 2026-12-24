// SPDX-License-Identifier: MIT

package categories_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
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
	if len(found) != 1 || found[0].CategoryID != "gone-used" || found[0].Repairable {
		t.Fatalf("found = %+v, want gone-used as non-repairable", found)
	}
	repaired, err := api.RepairMissing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if repaired.Removed != 0 || len(repaired.Remaining) != 1 {
		t.Fatalf("repaired = %+v, want 0 removed and 1 remaining", repaired)
	}
	if raw := strings.Join(naming(f, "gone-used"), ","); !strings.Contains(raw, "regularSpendOverrides.v1") {
		t.Fatalf("gone-used should remain in essentials: %s", raw)
	}
}
