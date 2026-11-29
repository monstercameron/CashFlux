// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"reflect"
	"strings"
	"testing"

	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// TestSortHeaderLabelsHaveTheirOwnElement keeps each sortable header's label in
// its own element, in every sort state. A header button that holds the label as
// bare text loses it in the browser as soon as the caret or spinner joins it,
// which leaves the sorted column with an arrow, no title and no accessible name.
// The test renderer applies text writes at once and so cannot show the loss; it
// guards the structure that prevents it.
func TestSortHeaderLabelsHaveTheirOwnElement(t *testing.T) {
	var move func(string)
	f := render.New(t)
	f.Render(uic.CreateElement(func(struct{}) uic.Node {
		sort := uic.UseState("")
		move = sort.Set
		return DataTable(DataTableProps{Columns: ariaCols(), Body: Tr(Td("r")), Sort: sort.Get(), Dir: "asc"})
	}, struct{}{}))

	for _, sorted := range []string{"", "date", "amount", ""} {
		move(sorted)
		f.Stabilize()
		var labels []string
		for _, n := range f.AllByTag("span") {
			if strings.Contains(n.Attr("class"), "th-label") {
				labels = append(labels, n.Text())
			}
		}
		if want := []string{"Date", "Amount"}; !reflect.DeepEqual(labels, want) {
			t.Errorf("sorted by %q: header labels = %v, want %v", sorted, labels, want)
		}
	}
}
