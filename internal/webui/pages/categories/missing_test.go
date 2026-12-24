// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package categories_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/categories"
)

type missingFake struct {
	*fake
	mu       sync.Mutex
	refs     []categories.MissingRef
	repaired int
}

func (m *missingFake) Missing(context.Context) ([]categories.MissingRef, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.refs), nil
}

func (m *missingFake) RepairMissing(context.Context) (categories.Repaired, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.repaired++
	m.refs = []categories.MissingRef{{CategoryID: "gone-inc", Use: categories.Use{Kind: categories.UsedByIncome}}}
	return categories.Repaired{Removed: 1, Remaining: slices.Clone(m.refs)}, nil
}

func (m *missingFake) repairedCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.repaired
}

func TestPageShowsMissingCategoryReferencesAndRepairsSafeOnes(t *testing.T) {
	f := &missingFake{
		fake: examples(),
		refs: []categories.MissingRef{
			{CategoryID: "gone-ess", Use: categories.Use{Kind: categories.UsedByEssentials}, Repairable: true},
			{CategoryID: "gone-inc", Use: categories.Use{Kind: categories.UsedByIncome}},
		},
	}
	s := open(t, f, "/categories")
	s.WaitFor("missing reference notices", has(s, "1 unused reference points to a deleted category.", "Income for your budgets"))
	s.Press("button", "Remove unused references")
	s.WaitFor("repair ran", func() bool { return f.repairedCount() == 1 })
	if !strings.Contains(s.Text(), "Income for your budgets") {
		t.Fatal("uncertain reference disappeared after repair")
	}
}
