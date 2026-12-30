// SPDX-License-Identifier: MIT

package syncengine_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

func TestCombineDoesNotResurrectRemovedRateAndKeepsUpdatedAt(t *testing.T) {
	base := seedUSDSettingsHousehold(t)

	// Local (Device A): removes CHF and adds GBP (dated Dec 28).
	dbA, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer dbA.Close()
	if err := dbA.Load(base); err != nil {
		t.Fatal(err)
	}
	curA, err := dbA.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	sA, err := dbA.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	delete(sA.FXRates, "CHF")
	delete(sA.FXUpdatedAt, "CHF")
	sA.FXRates["GBP"] = mustParseRate(t, "1.26")
	gbpDate := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	sA.FXUpdatedAt["GBP"] = gbpDate
	if err := dbA.PutSettings(sA); err != nil {
		t.Fatal(err)
	}
	_, pendingA, err := dbA.ChangesSince(curA)
	if err != nil {
		t.Fatal(err)
	}
	dsA, err := dbA.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	localJSON, err := store.Export(dsA)
	if err != nil {
		t.Fatal(err)
	}

	// Server (Device B): leaves CHF and adds CAD (dated Dec 28).
	dbB, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer dbB.Close()
	if err := dbB.Load(base); err != nil {
		t.Fatal(err)
	}
	sB, err := dbB.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	sB.FXRates["CAD"] = mustParseRate(t, "0.72")
	cadDate := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	sB.FXUpdatedAt["CAD"] = cadDate
	if err := dbB.PutSettings(sB); err != nil {
		t.Fatal(err)
	}
	dsB, err := dbB.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	serverJSON, err := store.Export(dsB)
	if err != nil {
		t.Fatal(err)
	}

	mergedJSON, _, err := syncengine.MergeDatasets(
		localJSON, serverJSON, pendingA,
		[]syncengine.RecordKey{{Table: "settings", ID: "app"}},
		syncengine.PreferLocal,
	)
	if err != nil {
		t.Fatalf("MergeDatasets: %v", err)
	}
	merged, err := store.Import(mergedJSON)
	if err != nil {
		t.Fatal(err)
	}
	if _, resurrected := merged.Settings.FXRates["CHF"]; resurrected {
		t.Fatalf("removed rate CHF was resurrected: %v", merged.Settings.FXRates)
	}
	if got := merged.Settings.FXUpdatedAt["CHF"]; !got.IsZero() {
		t.Fatalf("removed rate CHF kept FXUpdatedAt: %v", got)
	}
	if cad := merged.Settings.FXRates["CAD"]; cad.String() != "0.72" {
		t.Fatalf("server rate CAD = %v, want 0.72", cad)
	}
	if got := merged.Settings.FXUpdatedAt["CAD"]; !got.Equal(cadDate) {
		t.Fatalf("merged server rate CAD FXUpdatedAt = %v, want %v", got, cadDate)
	}
	if got := merged.Settings.FXUpdatedAt["GBP"]; !got.Equal(gbpDate) {
		t.Fatalf("local rate GBP FXUpdatedAt = %v, want %v", got, gbpDate)
	}

	// PreferServer keeps server's CHF and still preserves GBP's FXUpdatedAt.
	mergedSrvJSON, _, err := syncengine.MergeDatasets(
		localJSON, serverJSON, pendingA,
		[]syncengine.RecordKey{{Table: "settings", ID: "app"}},
		syncengine.PreferServer,
	)
	if err != nil {
		t.Fatalf("MergeDatasets PreferServer: %v", err)
	}
	mergedSrv, err := store.Import(mergedSrvJSON)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := mergedSrv.Settings.FXRates["CHF"]; !ok {
		t.Fatalf("PreferServer dropped server CHF rate: %v", mergedSrv.Settings.FXRates)
	}
	if got := mergedSrv.Settings.FXUpdatedAt["GBP"]; !got.Equal(gbpDate) {
		t.Fatalf("PreferServer local rate GBP FXUpdatedAt = %v, want %v", got, gbpDate)
	}
	if got := mergedSrv.Settings.FXUpdatedAt["CAD"]; !got.Equal(cadDate) {
		t.Fatalf("PreferServer server rate CAD FXUpdatedAt = %v, want %v", got, cadDate)
	}

	// Different base currencies never mix rates.
	sB.BaseCurrency = "EUR"
	if err := dbB.PutSettings(sB); err != nil {
		t.Fatal(err)
	}
	dsBEUR, err := dbB.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	serverEURJSON, err := store.Export(dsBEUR)
	if err != nil {
		t.Fatal(err)
	}
	mergedDiffJSON, _, err := syncengine.MergeDatasets(
		localJSON, serverEURJSON, pendingA,
		[]syncengine.RecordKey{{Table: "settings", ID: "app"}},
		syncengine.PreferLocal,
	)
	if err != nil {
		t.Fatalf("MergeDatasets different base: %v", err)
	}
	mergedDiff, err := store.Import(mergedDiffJSON)
	if err != nil {
		t.Fatal(err)
	}
	if _, mixed := mergedDiff.Settings.FXRates["CAD"]; mixed {
		t.Fatalf("rates from EUR base mixed into USD base: %v", mergedDiff.Settings.FXRates)
	}
}

func TestCombineKeepsServerDeletedRateWhenLocalUntouched(t *testing.T) {
	base := seedUSDSettingsHousehold(t)

	// Server deletes CHF and renames account a1.
	dbSrv, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer dbSrv.Close()
	if err := dbSrv.Load(base); err != nil {
		t.Fatal(err)
	}
	sSrv, err := dbSrv.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	delete(sSrv.FXRates, "CHF")
	delete(sSrv.FXUpdatedAt, "CHF")
	if err := dbSrv.PutSettings(sSrv); err != nil {
		t.Fatal(err)
	}
	if err := dbSrv.PutAccount(domain.Account{
		ID: "a1", Name: "Server Checking", Currency: "USD",
		Class: domain.ClassAsset, Type: domain.TypeChecking,
		OpeningBalance: money.New(100000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	dsSrv, err := dbSrv.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	srvJSON, err := store.Export(dsSrv)
	if err != nil {
		t.Fatal(err)
	}

	// Local only edits account a1 and never touches settings/app.
	dbLoc, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer dbLoc.Close()
	if err := dbLoc.Load(base); err != nil {
		t.Fatal(err)
	}
	curLoc, err := dbLoc.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	if err := dbLoc.PutAccount(domain.Account{
		ID: "a1", Name: "Local Checking", Currency: "USD",
		Class: domain.ClassAsset, Type: domain.TypeChecking,
		OpeningBalance: money.New(100000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	_, pendingLoc, err := dbLoc.ChangesSince(curLoc)
	if err != nil {
		t.Fatal(err)
	}
	dsLoc, err := dbLoc.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	locJSON, err := store.Export(dsLoc)
	if err != nil {
		t.Fatal(err)
	}

	for _, pref := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
		mergedJSON, _, err := syncengine.MergeDatasets(locJSON, srvJSON, pendingLoc, []syncengine.RecordKey{{Table: "accounts", ID: "a1"}}, pref)
		if err != nil {
			t.Fatalf("MergeDatasets(%s): %v", pref, err)
		}
		merged, err := store.Import(mergedJSON)
		if err != nil {
			t.Fatal(err)
		}
		if r, resurrected := merged.Settings.FXRates["CHF"]; resurrected {
			t.Errorf("pref=%s: server-deleted CHF was resurrected as %v", pref, r)
		}
		if got := merged.Settings.FXUpdatedAt["CHF"]; !got.IsZero() {
			t.Errorf("pref=%s: server-deleted CHF kept FXUpdatedAt %v", pref, got)
		}
	}
}
