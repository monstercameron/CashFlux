// SPDX-License-Identifier: MIT

package categorytree

import (
	"maps"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestRoots(t *testing.T) {
	got := Roots([]domain.Category{
		{ID: "food"}, {ID: "eating out", ParentID: "food"}, {ID: "lunch", ParentID: "eating out"},
		{ID: "orphan", ParentID: "gone"}, {ID: "self", ParentID: "self"},
		{ID: "b", ParentID: "c"}, {ID: "c", ParentID: "a"}, {ID: "a", ParentID: "b"}, {ID: "below", ParentID: "c"},
	})
	want := map[string]string{
		"food": "food", "eating out": "food", "lunch": "food", "orphan": "orphan", "self": "self",
		"a": "a", "b": "a", "c": "a", "below": "a",
	}
	if !maps.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}
