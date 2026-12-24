// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package categories_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/categories"
)

type missingFake struct {
	*fake
	refs     []categories.MissingRef
	repaired int
}

func (m *missingFake) Missing(context.Context) ([]categories.MissingRef, error) {
	return m.refs, nil
}

func (m *missingFake) RepairMissing(context.Context) (categories.Repaired, error) {
	m.repaired++
	m.refs = []categories.MissingRef{{CategoryID: "gone-inc", Use: categories.Use{Kind: categories.UsedByIncome}}}
	return categories.Repaired{Removed: 1, Remaining: m.refs}, nil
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
	s.WaitFor("repair ran", func() bool { return f.repaired == 1 })
	if !strings.Contains(s.Text(), "Income for your budgets") {
		t.Fatal("uncertain reference disappeared after repair")
	}
}
