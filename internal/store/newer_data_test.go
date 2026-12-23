// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/money"
)

var newerHouseholds = []string{"krw", "kwd", "usd", "krw_legacy"}

func readNewerFixture(t *testing.T, household, file string) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "newer", household, file)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	return raw
}

func seedExistingV2Store(t *testing.T) (*SQLiteStore, []byte) {
	t.Helper()
	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ds := Dataset{
		Accounts: []domain.Account{{
			ID:             "v2-acc-1",
			Name:           "Existing Checking",
			Class:          domain.ClassAsset,
			Type:           domain.TypeChecking,
			Currency:       "USD",
			OpeningBalance: money.New(100000, "USD"),
		}},
		Categories: []domain.Category{{ID: "v2-cat-1", Name: "Food"}},
		Transactions: []domain.Transaction{{
			ID:         "v2-tx-1",
			AccountID:  "v2-acc-1",
			CategoryID: "v2-cat-1",
			Date:       time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			Amount:     money.New(-1500, "USD"),
			Payee:      "Corner Market",
			Desc:       "Groceries",
		}},
		Settings: Settings{BaseCurrency: "USD"},
	}
	if err := s.Load(ds); err != nil {
		t.Fatal(err)
	}
	snap, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	before, err := Export(snap)
	if err != nil {
		t.Fatal(err)
	}
	return s, before
}

func TestNewerDataImportJSON(t *testing.T) {
	words := i18n.DefaultBundle()
	for _, hh := range newerHouseholds {
		t.Run(hh, func(t *testing.T) {
			s, before := seedExistingV2Store(t)
			raw := readNewerFixture(t, hh, "dataset.json")

			_, importErr := Import(raw)
			_, prepErr := PrepareDataset(raw)

			afterSnap, err := s.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			after, err := Export(afterSnap)
			if err != nil {
				t.Fatal(err)
			}

			// Verify store still accepts edits after refusal.
			editErr := s.PutTransaction(domain.Transaction{
				ID:         "v2-tx-after",
				AccountID:  "v2-acc-1",
				CategoryID: "v2-cat-1",
				Date:       time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC),
				Amount:     money.New(-500, "USD"),
				Payee:      "Bakery",
				Desc:       "Bread",
			})

			userText := ""
			if importErr != nil {
				userText = words.T(i18n.English, "settings.importErr", importErr.Error())
			}

			t.Logf("[IMPORT JSON | %s] refused=%v importErr=%q prepErr=%q originalUnchanged=%v stillUsable=%v userReads=%q",
				hh, importErr != nil, importErr, prepErr, bytes.Equal(before, after), editErr == nil, userText)

			if importErr == nil {
				t.Fatalf("expected Import to refuse schemaVersion 3 (%s)", hh)
			}
			if prepErr == nil {
				t.Fatalf("expected PrepareDataset to refuse schemaVersion 3 (%s)", hh)
			}
			if !bytes.Equal(before, after) {
				t.Fatalf("existing store changed after refused Import (%s)", hh)
			}
			if editErr != nil {
				t.Fatalf("store unusable after refused Import (%s): %v", hh, editErr)
			}
		})
	}
}

func TestNewerDataImportSQLiteFile(t *testing.T) {
	words := i18n.DefaultBundle()
	for _, hh := range newerHouseholds {
		t.Run(hh, func(t *testing.T) {
			s, before := seedExistingV2Store(t)
			raw := readNewerFixture(t, hh, "database.sqlite")

			_, importErr := ImportSQLiteFile(raw)

			afterSnap, err := s.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			after, err := Export(afterSnap)
			if err != nil {
				t.Fatal(err)
			}

			editErr := s.PutTransaction(domain.Transaction{
				ID:         "v2-tx-after",
				AccountID:  "v2-acc-1",
				CategoryID: "v2-cat-1",
				Date:       time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC),
				Amount:     money.New(-500, "USD"),
				Payee:      "Bakery",
				Desc:       "Bread",
			})

			userText := ""
			if importErr != nil {
				userText = words.T(i18n.English, "settings.importSQLiteErr", importErr.Error())
			}

			t.Logf("[IMPORT SQLITE | %s] refused=%v importErr=%q originalUnchanged=%v stillUsable=%v userReads=%q",
				hh, importErr != nil, importErr, bytes.Equal(before, after), editErr == nil, userText)

			if importErr == nil {
				t.Fatalf("expected ImportSQLiteFile to refuse user_version 3 (%s)", hh)
			}
			if !bytes.Equal(before, after) {
				t.Fatalf("existing store changed after refused ImportSQLiteFile (%s)", hh)
			}
			if editErr != nil {
				t.Fatalf("store unusable after refused ImportSQLiteFile (%s): %v", hh, editErr)
			}
		})
	}
}
