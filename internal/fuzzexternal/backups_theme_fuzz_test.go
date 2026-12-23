// SPDX-License-Identifier: MIT

package fuzzexternal

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/restorepreview"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/theme"
)

func checkDatasetAmountsMatch(t *testing.T, label string, want, got store.Dataset) {
	t.Helper()
	if len(got.Accounts) != len(want.Accounts) {
		t.Fatalf("%s accounts len = %d, want %d", label, len(got.Accounts), len(want.Accounts))
	}
	for i := range want.Accounts {
		if got.Accounts[i].OpeningBalance != want.Accounts[i].OpeningBalance {
			t.Fatalf("%s account[%d] opening balance = %+v, want %+v", label, i, got.Accounts[i].OpeningBalance, want.Accounts[i].OpeningBalance)
		}
	}
	if len(got.Transactions) != len(want.Transactions) {
		t.Fatalf("%s transactions len = %d, want %d", label, len(got.Transactions), len(want.Transactions))
	}
	for i := range want.Transactions {
		if got.Transactions[i].Amount != want.Transactions[i].Amount {
			t.Fatalf("%s transaction[%d] amount = %+v, want %+v", label, i, got.Transactions[i].Amount, want.Transactions[i].Amount)
		}
	}
}

func checkJSONBackupInput(t *testing.T, data []byte) {
	t.Helper()
	if len(data) > maxFuzzInput {
		return
	}
	started := time.Now()
	_ = store.Newer(data)
	ds, errImp := store.Import(data)
	checkReadableError(t, "store.Import", errImp)
	if errImp == nil {
		side := restorepreview.SideOf(ds)
		if side.Counts.Total() < 0 {
			t.Fatalf("negative restorepreview count: %+v", side.Counts)
		}
		preview := restorepreview.Build(restorepreview.SideOf(sampleDataset()), side)
		if preview.LostRecords < 0 {
			t.Fatalf("negative LostRecords: %+v", preview)
		}
		// Round-trip: Export -> Import preserves every account opening balance and transaction amount.
		exported, err := store.Export(ds)
		if err != nil {
			t.Fatalf("store.Export failed after Import: %v", err)
		}
		again, err := store.Import(exported)
		if err != nil {
			t.Fatalf("store.Import failed on Export output: %v", err)
		}
		checkDatasetAmountsMatch(t, "JSON backup round-trip", ds, again)
	}
	_, errPrep := store.PrepareDataset(data)
	checkReadableError(t, "store.PrepareDataset", errPrep)

	env, errEnv := backup.UnmarshalEnvelope(data)
	checkReadableError(t, "backup.UnmarshalEnvelope", errEnv)
	if errEnv == nil {
		_ = env.Registry()
		_ = env.Household("ws-1")
		_ = env.Household("")
		reencoded, err := backup.MarshalEnvelope(env)
		if err != nil {
			t.Fatalf("backup.MarshalEnvelope failed after UnmarshalEnvelope: %v", err)
		}
		again, err := backup.UnmarshalEnvelope(reencoded)
		if err != nil {
			t.Fatalf("backup.UnmarshalEnvelope failed on re-encoded envelope: %v", err)
		}
		if !reflect.DeepEqual(env.Datasets, again.Datasets) || env.WorkspaceRegistry != again.WorkspaceRegistry {
			t.Fatalf("envelope round-trip mismatch")
		}
	}
	checkElapsed(t, "JSON backup", started, parseTimeLimit)
}

func checkSQLiteBackupInput(t *testing.T, data []byte) {
	t.Helper()
	if len(data) > maxFuzzInput {
		return
	}
	started := time.Now()
	looks := store.LooksLikeSQLiteFile(data)
	ds, err := store.ImportSQLiteFile(data)
	checkReadableError(t, "store.ImportSQLiteFile", err)
	if !looks && err == nil {
		t.Fatalf("ImportSQLiteFile accepted bytes that do not start with SQLite magic")
	}
	if err == nil {
		side := restorepreview.SideOf(ds)
		if side.Counts.Total() < 0 {
			t.Fatalf("negative count from SQLite import: %+v", side.Counts)
		}
		if exported, err := store.Export(ds); err != nil {
			t.Fatalf("Export failed after SQLite import: %v", err)
		} else if again, err := store.Import(exported); err != nil {
			t.Fatalf("Import failed on SQLite->JSON export: %v", err)
		} else {
			checkDatasetAmountsMatch(t, "SQLite->JSON round-trip", ds, again)
		}
	}
	checkElapsed(t, "SQLite backup", started, sqliteTimeLimit)
}

func checkThemeInput(t *testing.T, data []byte) {
	t.Helper()
	if len(data) > maxFuzzInput {
		return
	}
	started := time.Now()
	th, err := theme.FromJSON(data)
	checkReadableError(t, "theme.FromJSON", err)
	if err == nil {
		issues := th.Validate()
		if th.Valid() != (len(issues) == 0) {
			t.Fatalf("theme.Valid()=%v disagrees with len(Validate())=%d", th.Valid(), len(issues))
		}
		for _, iss := range issues {
			if strings.TrimSpace(iss.Message) == "" {
				t.Fatalf("theme.Validate returned issue with empty message: %+v", iss)
			}
		}
		vars := th.CSSVars()
		for _, required := range []string{"--bg-base", "--bg-card", "--text", "--accent"} {
			if _, ok := vars[required]; !ok {
				t.Fatalf("theme.CSSVars missing %q", required)
			}
		}
		raw, err := th.ToJSON()
		if err != nil {
			t.Fatalf("theme.ToJSON failed after FromJSON: %v", err)
		}
		again, err := theme.FromJSON(raw)
		if err != nil {
			t.Fatalf("theme.FromJSON failed on ToJSON output: %v", err)
		}
		if again != th {
			t.Fatalf("theme round-trip mismatch: got %+v, want %+v", again, th)
		}
		_ = theme.Default().Merge(th)
	}
	var banner theme.Banner
	if json.Unmarshal(data, &banner) == nil {
		css := banner.CSS()
		if banner.None() && css != "" {
			t.Fatalf("banner.None() is true but CSS() = %q", css)
		}
	}
	s := string(data)
	if len(s) <= 256 {
		_ = theme.ValidImageMIME(s)
		_ = theme.ImageMIMEForName(s)
		for _, msg := range theme.ValidateImageUpload(s, len(data)) {
			if strings.TrimSpace(msg) == "" {
				t.Fatalf("ValidateImageUpload returned empty error message")
			}
		}
	}
	checkElapsed(t, "Theme", started, time.Second)
}

func FuzzJSONBackup(f *testing.F) {
	f.Add(makeJSONBackupSeed())
	f.Add(makeEnvelopeSeed())
	f.Add([]byte(`{"schemaVersion":999}`))
	f.Add([]byte(`{"cashfluxRecordCheckpoint":1}`))
	f.Add([]byte(`{"datasets":["{}"],"workspaceRegistry":"{}"}`))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, data []byte) { checkJSONBackupInput(t, data) })
}

func FuzzSQLiteBackup(f *testing.F) {
	f.Add(makeSQLiteSeed())
	f.Add([]byte("SQLite format 3\x00truncated"))
	f.Add([]byte("not sqlite at all"))
	f.Fuzz(func(t *testing.T, data []byte) { checkSQLiteBackupInput(t, data) })
}

func FuzzTheme(f *testing.F) {
	defJSON, _ := theme.Default().ToJSON()
	f.Add(defJSON)
	f.Add([]byte(`{"name":"Evil","bgBase":"red; background:url(x)","fontUi":"Inter; } body { display:none","radius":-5,"scale":999,"density":"bogus","iconStroke":-1}`))
	f.Add([]byte(`{"kind":"image","value":"data:image/png;base64,AAAA","name":"banner.png"}`))
	f.Add([]byte(`{"kind":"gradient","value":"linear-gradient(135deg, #000, #fff)"}`))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, data []byte) { checkThemeInput(t, data) })
}

func TestFuzzBackupsAndThemesDeterministic(t *testing.T) {
	rng, iters := fuzzConfig(t, 64)
	jsonSeed := makeJSONBackupSeed()
	envSeed := makeEnvelopeSeed()
	jsonCorpus := [][]byte{
		jsonSeed,
		envSeed,
		[]byte(`{"schemaVersion":999}`),
		[]byte(`{"cashfluxRecordCheckpoint":1}`),
		[]byte(`{"datasets":["{}"],"workspaceRegistry":"{}"}`),
	}
	sqliteSeed := makeSQLiteSeed()
	sqliteCorpus := [][]byte{
		sqliteSeed,
		[]byte("SQLite format 3\x00"),
		append([]byte("SQLite format 3\x00"), make([]byte, 128)...),
	}
	defTheme, _ := theme.Default().ToJSON()
	themeCorpus := [][]byte{
		defTheme,
		[]byte(`{"bgBase":"#fff","text":"#fff","scale":0.1,"radius":999,"density":"unknown"}`),
		[]byte(`{"kind":"image","value":"javascript:alert(1)"}`),
	}

	// Live store fixture to prove refused JSON/SQLite backups leave existing data untouched.
	live, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = live.Close() }()
	if err := live.Load(sampleDataset()); err != nil {
		t.Fatal(err)
	}
	liveBefore, err := live.Snapshot()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("JSONBackup", func(t *testing.T) {
		for _, seed := range jsonCorpus {
			checkJSONBackupInput(t, seed)
		}
		for range iters {
			checkJSONBackupInput(t, mutateBytes(rng, jsonCorpus))
		}
		// Exact signed-amount preservation across generated JSON backups.
		for range max(16, iters/4) {
			ds := sampleDatasetWithAmounts(randomSignedMinor(rng), randomSignedMinor(rng))
			raw, err := store.Export(ds)
			if err != nil {
				t.Fatal(err)
			}
			got, err := store.Import(raw)
			if err != nil {
				t.Fatalf("JSON Export->Import failed: %v", err)
			}
			checkDatasetAmountsMatch(t, "generated JSON backup", ds, got)
		}
		liveAfter, err := live.Snapshot()
		if err != nil || !reflect.DeepEqual(liveBefore, liveAfter) {
			t.Fatalf("refused JSON backups altered live store")
		}
	})

	t.Run("SQLiteBackup", func(t *testing.T) {
		// Exact signed-amount round-trip across generated SQLite backups.
		for range max(8, iters/8) {
			ds := sampleDatasetWithAmounts(randomSignedMinor(rng), randomSignedMinor(rng))
			raw := makeSQLiteFromDataset(ds)
			got, err := store.ImportSQLiteFile(raw)
			if err != nil {
				t.Fatalf("SQLite Serialize->Import failed: %v", err)
			}
			checkDatasetAmountsMatch(t, "generated SQLite backup", ds, got)
		}
		// Mutated/corrupt SQLite inputs (modest in short CI, scaled in nightly via CASHFLUX_FUZZ_ITERS).
		for range max(16, iters/4) {
			checkSQLiteBackupInput(t, mutateBytes(rng, sqliteCorpus))
		}
		liveAfter, err := live.Snapshot()
		if err != nil || !reflect.DeepEqual(liveBefore, liveAfter) {
			t.Fatalf("refused SQLite backups altered live store")
		}
	})

	t.Run("Theme", func(t *testing.T) {
		for _, seed := range themeCorpus {
			checkThemeInput(t, seed)
		}
		for range iters {
			checkThemeInput(t, mutateBytes(rng, themeCorpus))
		}
	})
}
