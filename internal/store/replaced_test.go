// SPDX-License-Identifier: MIT

package store

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestReplacedRecordCount(t *testing.T) {
	export := func(ds Dataset) []byte {
		t.Helper()
		raw, err := Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}

	base := EmptyDataset()
	base.Accounts = []domain.Account{
		{ID: "acc-1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1000, "USD")},
	}
	base.Tasks = []domain.Task{
		{ID: "t-1", Title: "Pay rent", Status: domain.StatusOpen},
	}
	baseJSON := export(base)

	// Identical copies replace nothing.
	if n, err := ReplacedRecordCount(baseJSON, baseJSON); err != nil || n != 0 {
		t.Fatalf("identical = (%d, %v), want (0, nil)", n, err)
	}

	// Strictly additive incoming copy replaces nothing.
	added := base
	added.Accounts = append([]domain.Account(nil), base.Accounts...)
	added.Accounts = append(added.Accounts, domain.Account{
		ID: "acc-2", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: money.New(500, "USD"),
	})
	if n, err := ReplacedRecordCount(baseJSON, export(added)); err != nil || n != 0 {
		t.Fatalf("additive = (%d, %v), want (0, nil)", n, err)
	}

	// Device-local KV/SettingsKV differences are ignored.
	kvOnly := base
	kvOnly.KV = map[string]string{"ui": "diff"}
	kvOnly.SettingsKV = map[string]string{"theme": "dark"}
	if n, err := ReplacedRecordCount(baseJSON, export(kvOnly)); err != nil || n != 0 {
		t.Fatalf("kv-only = (%d, %v), want (0, nil)", n, err)
	}

	// Removing one record and turning back an edit on another counts both.
	older := EmptyDataset()
	older.Accounts = []domain.Account{
		{ID: "acc-1", Name: "Old name", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1000, "USD")},
	}
	if n, err := ReplacedRecordCount(baseJSON, export(older)); err != nil || n != 2 {
		t.Fatalf("removed+changed = (%d, %v), want (2, nil)", n, err)
	}

	// PayeeAlias removed counts 1.
	withAlias := base
	withAlias.PayeeAliases = []domain.PayeeAlias{{ID: "pa-1", RawPayee: "AMZN", Display: "Amazon"}}
	if n, err := ReplacedRecordCount(export(withAlias), baseJSON); err != nil || n != 1 {
		t.Fatalf("removed alias = (%d, %v), want (1, nil)", n, err)
	}

	// Changed settings counts 1.
	diffSettings := base
	diffSettings.Settings.BaseCurrency = "EUR"
	if n, err := ReplacedRecordCount(export(diffSettings), baseJSON); err != nil || n != 1 {
		t.Fatalf("changed settings = (%d, %v), want (1, nil)", n, err)
	}

	// Changed household KV value (e.g. amount to keep) counts 1.
	keepA := base
	keepA.KV = map[string]string{"cashflux:keep": `{"minor":1111,"currency":"USD"}`}
	keepB := base
	keepB.KV = map[string]string{"cashflux:keep": `{"minor":2222,"currency":"USD"}`}
	if n, err := ReplacedRecordCount(export(keepA), export(keepB)); err != nil || n != 1 {
		t.Fatalf("changed household KV = (%d, %v), want (1, nil)", n, err)
	}

	// Device-local visits, locks, credentials, and lastSeen never count.
	ownA := base
	ownA.KV = map[string]string{
		"cashflux:visit:lastOpen":  "2026-01-01T00:00:00Z",
		"cashflux:notify:lastSeen": "2026-01-01T00:00:00Z",
		"cashflux:credvault":       "v1",
		"cashflux:member-pins":     "p1",
		"cashflux:applock":         "l1",
		"cashflux:cred:sync":       "c1",
		"cashflux:webauthn-id":     "w1",
	}
	ownB := base
	ownB.KV = map[string]string{
		"cashflux:visit:lastOpen":  "2026-02-02T00:00:00Z",
		"cashflux:notify:lastSeen": "2026-02-02T00:00:00Z",
		"cashflux:credvault":       "v2",
	}
	if n, err := ReplacedRecordCount(export(ownA), export(ownB)); err != nil || n != 0 {
		t.Fatalf("device-local KV = (%d, %v), want (0, nil)", n, err)
	}

	// Preferences: connection-only differences count 0; household preference change counts 1.
	prefsConnA := base
	prefsConnA.SettingsKV = map[string]string{
		"cashflux:prefs": `{"weekStart":"monday","serverUrl":"http://a","serverToken":"t1","backendDisabled":false}`,
	}
	prefsConnB := base
	prefsConnB.SettingsKV = map[string]string{
		"cashflux:prefs": `{"weekStart":"monday","serverUrl":"http://b","serverToken":"t2","backendDisabled":true}`,
	}
	if n, err := ReplacedRecordCount(export(prefsConnA), export(prefsConnB)); err != nil || n != 0 {
		t.Fatalf("prefs connection-only = (%d, %v), want (0, nil)", n, err)
	}
	prefsHouseB := base
	prefsHouseB.SettingsKV = map[string]string{
		"cashflux:prefs": `{"weekStart":"sunday","serverUrl":"http://b"}`,
	}
	if n, err := ReplacedRecordCount(export(prefsConnA), export(prefsHouseB)); err != nil || n != 1 {
		t.Fatalf("prefs household change = (%d, %v), want (1, nil)", n, err)
	}

	// Saved lists and alert state: strictly additive counts 0; dropped/changed item counts 1.
	viewsA := base
	viewsA.SettingsKV = map[string]string{
		"cashflux:saved-txn-views": `{"v1":"{\"id\":\"v1\",\"name\":\"Groceries\"}"}`,
		"cashflux:notify:read":     `["n1"]`,
	}
	viewsAdded := base
	viewsAdded.SettingsKV = map[string]string{
		"cashflux:saved-txn-views": `{"v1":"{\"id\":\"v1\",\"name\":\"Groceries\"}","v2":"{\"id\":\"v2\",\"name\":\"Rent\"}"}`,
		"cashflux:notify:read":     `["n1","n2"]`,
	}
	if n, err := ReplacedRecordCount(export(viewsA), export(viewsAdded)); err != nil || n != 0 {
		t.Fatalf("strictly additive lists = (%d, %v), want (0, nil)", n, err)
	}
	viewsDropped := base
	viewsDropped.SettingsKV = map[string]string{
		"cashflux:saved-txn-views": `{"v2":"{\"id\":\"v2\",\"name\":\"Rent\"}"}`,
		"cashflux:notify:read":     `[]`,
	}
	if n, err := ReplacedRecordCount(export(viewsA), export(viewsDropped)); err != nil || n != 2 {
		t.Fatalf("dropped list + alert state = (%d, %v), want (2, nil)", n, err)
	}
}

// Contents that a restore left in the record of a file are of this device. A copy without them replaces
// nothing, and one with another name for the file does.
func TestReplacedRecordCountIgnoresContentsOfFiles(t *testing.T) {
	ds := EmptyDataset()
	ds.Artifacts = []domain.Artifact{{ID: "photo", Name: "Roof", Kind: "image", File: "roof.png", MIME: "image/png", Size: 7, Bytes: []byte("picture")}}
	count := func(name string) int {
		t.Helper()
		other := ds
		other.Artifacts = []domain.Artifact{ds.Artifacts[0]}
		other.Artifacts[0].Bytes, other.Artifacts[0].Name = nil, name
		here, err := Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		there, err := Export(other)
		if err != nil {
			t.Fatal(err)
		}
		n, err := ReplacedRecordCount(here, there)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if same, renamed := count("Roof"), count("New roof"); same != 0 || renamed != 1 {
		t.Errorf("without the contents it replaces %d, with another name %d", same, renamed)
	}
}
