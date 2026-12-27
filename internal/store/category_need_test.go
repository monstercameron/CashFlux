// SPDX-License-Identifier: MIT

package store

import (
	"encoding/json"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// Report R7-S8-2: Category.Need survives SQLite store put/get and JSON export/import,
// and older JSON files without "need" load cleanly with NeedUnset.
func TestCategoryNeedRoundTripAndLegacyLoad(t *testing.T) {
	s := newStore(t)
	if err := s.PutCategory(domain.Category{ID: "housing", Name: "Housing", Kind: domain.KindExpense, Need: domain.NeedNeed}); err != nil {
		t.Fatalf("put need: %v", err)
	}
	if err := s.PutCategory(domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense, Need: domain.NeedWant}); err != nil {
		t.Fatalf("put want: %v", err)
	}
	if err := s.PutCategory(domain.Category{ID: "legacy", Name: "Legacy", Kind: domain.KindExpense}); err != nil {
		t.Fatalf("put legacy: %v", err)
	}

	ds, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	raw, err := Export(ds)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	ds2, err := Import(raw)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	s2 := newStore(t)
	if err := s2.Load(ds2); err != nil {
		t.Fatalf("Load: %v", err)
	}
	for id, want := range map[string]domain.CategoryNeed{
		"housing": domain.NeedNeed,
		"fun":     domain.NeedWant,
		"legacy":  domain.NeedUnset,
	} {
		got, ok, err := s2.GetCategory(id)
		if err != nil || !ok {
			t.Fatalf("GetCategory(%s): ok=%v err=%v", id, ok, err)
		}
		if got.Need != want {
			t.Errorf("%s Need = %q, want %q", id, got.Need, want)
		}
	}

	// Older files without the "need" key unmarshal cleanly as NeedUnset.
	var old domain.Category
	if err := json.Unmarshal([]byte(`{"id":"old","name":"Old","kind":"expense"}`), &old); err != nil {
		t.Fatalf("unmarshal legacy category: %v", err)
	}
	if old.Need != domain.NeedUnset {
		t.Errorf("legacy Need = %q, want empty", old.Need)
	}
}
