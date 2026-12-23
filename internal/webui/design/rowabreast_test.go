// SPDX-License-Identifier: MIT

package design

import (
	"testing"

	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// The buttons of a row take the place of facts that say nothing, and a title takes it when there are
// no buttons. Facts begin in the third column.
func TestPlacesOfARowWithItsFactsAbreast(t *testing.T) {
	pay := []widgets.Action{{ID: "pay"}}
	for _, c := range []struct {
		name    string
		facts   []string
		title   int
		buttons string
	}{
		{"every fact says something", []string{"Food", "Checking"}, 3, "5 / 9"},
		{"the first says nothing", []string{"", "Checking"}, 4, "3 / 4"},
		{"one between others says nothing", []string{"Food", "", "Dec 3"}, 3, "4 / 5"},
		{"none says anything", []string{"", "", ""}, 9, "3 / 9"},
		{"there are none", nil, 9, "3 / 9"},
	} {
		row := Row{}
		for _, text := range c.facts {
			row.Facts = append(row.Facts, Fact{Text: text})
		}
		if got := titleEnd(row); got != c.title {
			t.Errorf("%s: the title ends at %d, want %d", c.name, got, c.title)
		}
		row.Actions = pay
		if got := titleEnd(row); got != firstFact {
			t.Errorf("%s: beside buttons the title ends at %d", c.name, got)
		}
		if got := buttonsPlace(row); got != c.buttons {
			t.Errorf("%s: the buttons stand at %s, want %s", c.name, got, c.buttons)
		}
	}
}
