// SPDX-License-Identifier: MIT

package store

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestImportBreaksCategoryCyclesSelfAndDanglingParents(t *testing.T) {
	ds := SampleDataset()
	ds.Categories = []domain.Category{
		{ID: "aa", Name: "A", Kind: domain.KindExpense, ParentID: "cc"},
		{ID: "bb", Name: "B", Kind: domain.KindExpense, ParentID: "aa"},
		{ID: "cc", Name: "C", Kind: domain.KindExpense, ParentID: "bb"},
		{ID: "self", Name: "Self", Kind: domain.KindExpense, ParentID: "self"},
		{ID: "gone", Name: "Gone", Kind: domain.KindExpense, ParentID: "nowhere"},
		{ID: "ok", Name: "OK", Kind: domain.KindExpense, ParentID: "cc"},
	}
	raw, err := Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	parents := map[string]string{}
	for _, c := range got.Categories {
		parents[c.ID] = c.ParentID
	}
	want := map[string]string{
		"aa":   "",
		"bb":   "aa",
		"cc":   "bb",
		"self": "",
		"gone": "nowhere",
		"ok":   "cc",
	}
	for id, w := range want {
		if parents[id] != w {
			t.Errorf("%s parent = %q, want %q", id, parents[id], w)
		}
	}
}
