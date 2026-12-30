// SPDX-License-Identifier: MIT

package syncengine

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/store"
)

func TestCollectResolvedChangesPropagatesErrorsAndUsesAppSettingsRow(t *testing.T) {
	t.Run("postprocess settings change replays onto settings/app", func(t *testing.T) {
		db, err := store.NewMemory()
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		before := store.EmptyDataset()
		before.Settings.BaseCurrency = "USD"
		if err := db.Load(before); err != nil {
			t.Fatal(err)
		}
		cur, err := db.ChangeCursor()
		if err != nil {
			t.Fatal(err)
		}
		after := before
		after.Settings.BaseCurrency = "EUR"
		after.KV = map[string]string{"cashflux:occurrences:paid": `{"r0|2026-01-01":"2026-01-01T00:00:00Z"}`}

		changes, err := collectResolvedChanges(db, cur, before, after, nil)
		if err != nil {
			t.Fatalf("collectResolvedChanges: %v", err)
		}
		var sawSettings, sawKV bool
		for _, c := range changes {
			if c.Table == "settings" && c.ID == "app" {
				sawSettings = true
			}
			if c.Table == valueTable && c.ID == "cashflux:occurrences:paid" {
				sawKV = true
			}
		}
		if !sawSettings || !sawKV {
			t.Fatalf("changes = %+v, want settings/app and %s/cashflux:occurrences:paid", changes, valueTable)
		}
	})

	t.Run("expired capture cursor returns nil changes so snapshot stays unexplained", func(t *testing.T) {
		db, err := store.NewMemory()
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		before := store.EmptyDataset()
		if err := db.Load(before); err != nil {
			t.Fatal(err)
		}
		// Advance the cursor and prune past it so beforeCur (0) is expired.
		if err := db.SetKV("k1", "v1"); err != nil {
			t.Fatal(err)
		}
		cur, err := db.ChangeCursor()
		if err != nil {
			t.Fatal(err)
		}
		if err := db.PruneChanges(cur); err != nil {
			t.Fatal(err)
		}
		changes, err := collectResolvedChanges(db, 0, before, before, nil)
		if err != nil {
			t.Fatalf("expired cursor err = %v, want nil", err)
		}
		if changes != nil {
			t.Fatalf("expired cursor changes = %+v, want nil (never partial)", changes)
		}
	})

	t.Run("replay and ChangesSince errors on closed store are returned", func(t *testing.T) {
		db, err := store.NewMemory()
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		before := store.EmptyDataset()
		after := store.EmptyDataset()
		after.KV = map[string]string{"k": "v"}

		if changes, err := collectResolvedChanges(db, 0, before, after, nil); err == nil || len(changes) != 0 {
			t.Fatalf("closed store with postChanges = (%v, %v), want error and no changes", changes, err)
		}
		if changes, err := collectResolvedChanges(db, 0, before, before, nil); err == nil || len(changes) != 0 {
			t.Fatalf("closed store ChangesSince = (%v, %v), want error and no changes", changes, err)
		}
	})
}
