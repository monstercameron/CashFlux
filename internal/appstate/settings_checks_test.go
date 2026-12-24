// SPDX-License-Identifier: MIT

package appstate

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/emergencypack"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
)

func sampleOffsets(n int, limit int) []int {
	if n <= 0 {
		return []int{0}
	}
	seen := map[int]bool{}
	var out []int
	add := func(i int) {
		if i >= 0 && i < n && !seen[i] {
			seen[i] = true
			out = append(out, i)
		}
	}
	for _, fixed := range []int{0, 1, 2, 15, 16, 17, 59, 60, 63, 64, n - 17, n - 16, n - 2, n - 1} {
		add(fixed)
	}
	for i := 1; i < limit; i++ {
		add((n * i) / limit)
	}
	slices.Sort(out)
	return out
}

func structuralJSONOffsets(data []byte, limit int) []int {
	var hits []int
	for i, b := range data {
		switch b {
		case '{', '}', '[', ']', ':', ',', '"':
			hits = append(hits, i)
		}
	}
	if len(hits) <= limit {
		return hits
	}
	out := make([]int, 0, limit)
	for i := range limit {
		out = append(out, hits[(len(hits)*i)/limit])
	}
	return out
}

func seedChecksDataset() store.Dataset {
	ds := store.EmptyDataset()
	ds.Members = []domain.Member{{ID: "m1", Name: "Owner", Role: domain.RoleOwner}}
	ds.Accounts = []domain.Account{{
		ID: "a1", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: money.New(50000, "USD"),
	}}
	ds.Transactions = []domain.Transaction{{
		ID: "t1", AccountID: "a1", Desc: "Groceries", Date: time.Date(2026, 4, 3, 0, 0, 0, 0, time.UTC), Amount: money.New(-4500, "USD"),
	}}
	ds.Settings.BaseCurrency = "USD"
	ds.SettingsKV = map[string]string{prefs.StorageKey: `{"theme":"dark","serverUrl":"https://mine.example.test","serverToken":"CF442-MINE-TOKEN"}`}
	return ds
}

// TestDamagedHouseholdFilesLeaveStateUnchanged cuts and modifies household JSON
// and SQLite exports at many offsets and verifies failed imports leave all
// stored data byte-for-byte unchanged.
func TestDamagedHouseholdFilesLeaveStateUnchanged(t *testing.T) {
	a, err := New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	baseDS := seedChecksDataset()
	if err := a.store.Load(baseDS); err != nil {
		t.Fatal(err)
	}
	before, err := a.store.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	beforeJSON, err := store.Export(before)
	if err != nil {
		t.Fatal(err)
	}
	assertSame := func(t *testing.T, label string) {
		t.Helper()
		after, err := a.store.Snapshot()
		if err != nil {
			t.Fatalf("%s snapshot: %v", label, err)
		}
		afterJSON, err := store.Export(after)
		if err != nil {
			t.Fatalf("%s export: %v", label, err)
		}
		if !bytes.Equal(beforeJSON, afterJSON) {
			t.Fatalf("%s modified stored state", label)
		}
	}

	// Valid source files from a distinct household.
	incoming := store.EmptyDataset()
	incoming.Accounts = []domain.Account{{ID: "in-acc", Name: "Incoming", Currency: "EUR"}}
	incoming.Transactions = []domain.Transaction{{ID: "in-tx", AccountID: "in-acc", Desc: "Coffee", Amount: money.New(-350, "EUR"), Date: time.Date(2026, 4, 4, 0, 0, 0, 0, time.UTC)}}
	incoming.Settings.BaseCurrency = "EUR"
	inJSON, err := store.Export(incoming)
	if err != nil {
		t.Fatal(err)
	}
	inSQLite, err := serializeSQLiteDataset(incoming)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("ImportFile-and-ImportJSONWithBlobs", func(t *testing.T) {
		trimmed := len(bytes.TrimRight(inJSON, " \t\r\n"))
		for _, cut := range sampleOffsets(trimmed, 24) {
			if err := a.ImportFile(inJSON[:cut]); err == nil {
				t.Errorf("ImportFile accepted JSON cut at %d/%d", cut, trimmed)
			}
			assertSame(t, "ImportFile cut")
			if err := a.ImportJSONWithBlobs(inJSON[:cut]); err == nil {
				t.Errorf("ImportJSONWithBlobs accepted JSON cut at %d/%d", cut, trimmed)
			}
			assertSame(t, "ImportJSONWithBlobs cut")
			if _, err := DatasetFromFile(inJSON[:cut], beforeJSON); err == nil {
				t.Errorf("DatasetFromFile accepted JSON cut at %d/%d", cut, trimmed)
			}
		}
		for _, pos := range append(sampleOffsets(len(inJSON), 24), structuralJSONOffsets(inJSON, 24)...) {
			damaged := bytes.Clone(inJSON)
			damaged[pos] ^= 0xFF
			if err := a.ImportFile(damaged); err != nil {
				assertSame(t, "ImportFile flip")
			}
			if err := a.ImportJSONWithBlobs(damaged); err != nil {
				assertSame(t, "ImportJSONWithBlobs flip")
			}
			// Reload base state if a flip happened to produce a valid JSON string mutation.
			if err := a.store.Load(baseDS); err != nil {
				t.Fatal(err)
			}
		}
	})

	t.Run("ImportSQLite", func(t *testing.T) {
		for _, cut := range sampleOffsets(len(inSQLite), 24) {
			if err := a.ImportSQLite(inSQLite[:cut]); err == nil {
				t.Errorf("ImportSQLite accepted SQLite cut at %d/%d", cut, len(inSQLite))
			}
			assertSame(t, "ImportSQLite cut")
		}
		for _, pos := range sampleOffsets(len(inSQLite), 32) {
			damaged := bytes.Clone(inSQLite)
			damaged[pos] ^= 0xFF
			err := a.ImportSQLite(damaged)
			if (pos < 18 || (pos >= 28 && pos < 32) || (pos >= 60 && pos < 64)) && err == nil {
				t.Errorf("ImportSQLite accepted header flip at %d", pos)
			}
			if err != nil {
				assertSame(t, "ImportSQLite flip")
			}
			if err := a.store.Load(baseDS); err != nil {
				t.Fatal(err)
			}
		}
	})
}

// TestNoSecretsInAppstateExports places unique markers in every secret field
// and verifies none appear in any appstate export, sync snapshot, or rendered
// emergency pack.
func TestNoSecretsInAppstateExports(t *testing.T) {
	var markers []string
	mark := func(s string) string {
		markers = append(markers, s)
		return s
	}

	ds := seedChecksDataset()
	ds.Settings.OpenAIKey = mark("CF442-APP-OPENAIKEY")
	ds.Settings.OpenAIBaseURL = mark("https://cf442-app-ai.example.test/v1")

	prefsObj := map[string]any{"theme": "dark"}
	for _, name := range prefs.Credentials() {
		prefsObj[name] = mark("CF442-APP-PREF-" + name)
	}
	prefsRaw, err := json.Marshal(prefsObj)
	if err != nil {
		t.Fatal(err)
	}
	ds.KV = map[string]string{prefs.StorageKey: string(prefsRaw)}
	ds.SettingsKV = map[string]string{prefs.StorageKey: string(prefsRaw)}
	for _, name := range OwnNames() {
		m := mark("CF442-APP-OWN-" + name)
		ds.KV[name] = m
		ds.SettingsKV[name] = m
	}
	for _, prefix := range OwnGroups() {
		k := prefix + "cf442"
		m := mark("CF442-APP-GRP-" + k)
		ds.KV[k] = m
		ds.SettingsKV[k] = m
	}
	for _, entry := range atrest.Catalog() {
		if entry.Class != atrest.ShouldNotPersist {
			continue
		}
		k := "cashflux:" + strings.TrimSuffix(entry.Key, "*")
		if strings.HasSuffix(k, ":") {
			k += "cf442"
		}
		m := mark("CF442-APP-SNP-" + k)
		ds.KV[k] = m
		ds.SettingsKV[k] = m
	}

	a, err := New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.store.Load(ds); err != nil {
		t.Fatal(err)
	}
	saved, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	bundle := map[string]string{"cashflux:dataset": string(saved), prefs.StorageKey: string(prefsRaw)}
	for k, v := range ds.KV {
		bundle[k] = v
	}

	pack := a.BuildEmergencyPack("Owner", "", nil, true, time.Date(2026, 4, 5, 0, 0, 0, 0, time.UTC))
	outputs := []struct {
		name     string
		data     []byte
		isSQLite bool
	}{
		{name: "ExportJSON", data: mustBytes(t, a.ExportJSON)},
		{name: "ExportJSONWithBlobs", data: mustBytes(t, a.ExportJSONWithBlobs)},
		{name: "ExportJSONRedactedWithBlobs", data: mustBytes(t, a.ExportJSONRedactedWithBlobs)},
		{name: "ExportSQLite", data: mustBytes(t, a.ExportSQLite), isSQLite: true},
		{name: "ExportSQLiteWithResolver", data: mustBytes(t, func() ([]byte, error) { return a.ExportSQLiteWithResolver(nil) }), isSQLite: true},
		{name: "ExportSQLiteRecovery", data: mustBytes(t, func() ([]byte, error) { d, _, e := a.ExportSQLiteRecovery(); return d, e }), isSQLite: true},
		{name: "ExportCSV", data: mustBytes(t, a.ExportCSV)},
		{name: "CompleteArtifactSnapshot", data: mustBytes(t, func() ([]byte, error) { return a.CompleteArtifactSnapshot(saved) })},
		{name: "DatasetForFile", data: mustBytes(t, func() ([]byte, error) { return DatasetForFile(saved) })},
		{name: "ValuesForFile", data: mustBytes(t, func() ([]byte, error) { return json.Marshal(ValuesForFile(bundle, "cashflux:dataset")) })},
		{name: "EmergencyPackHTML", data: []byte(emergencypack.RenderHTML(pack))},
		{name: "EmergencyPackText", data: []byte(emergencypack.RenderText(pack))},
	}

	for _, out := range outputs {
		assertNoMarkers(t, out.name, out.data, markers)
		if out.isSQLite {
			gotDS, err := store.ImportSQLiteFile(out.data)
			if err != nil {
				t.Fatalf("%s re-import SQLite: %v", out.name, err)
			}
			decoded, err := store.Export(gotDS)
			if err != nil {
				t.Fatalf("%s export decoded SQLite: %v", out.name, err)
			}
			assertNoMarkers(t, out.name+"(decoded)", decoded, markers)
		}
	}
}

func mustBytes(t *testing.T, fn func() ([]byte, error)) []byte {
	t.Helper()
	b, err := fn()
	if err != nil {
		t.Fatal(err)
	}
	return b
}
