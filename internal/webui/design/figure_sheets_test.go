// SPDX-License-Identifier: MIT

package design

import (
	"reflect"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/css"
)

// TestSheetsPutTogetherOnceLookTheSame compares the sheets made in advance with what the framework makes
// of the single ones on an element.
func TestSheetsPutTogetherOnceLookTheSame(t *testing.T) {
	for name, c := range map[string]struct {
		once  css.Sheet
		parts []css.Sheet
	}{
		"layer": {layerPlace.Sheet(), []css.Sheet{layerStyle.Sheet(), placedStyle.Sheet()}},
		"quick": {quickPlace.Sheet(), []css.Sheet{layerStyle.Sheet(), quickStyle.Sheet(), placedStyle.Sheet()}},
		"still": {stillPlace.Sheet(), []css.Sheet{layerStill.Sheet(), placedStyle.Sheet()}},
	} {
		var class string
		var entries any
		if len(c.parts) == 2 {
			class, entries = css.MergeSheets(c.parts[0], c.parts[1])
		} else {
			class, entries = css.MergeSheets(c.parts[0], c.parts[1], c.parts[2])
		}
		if got := c.once.StyleClassName(); got != class {
			t.Errorf("%s has the class %s, want %s", name, got, class)
		}
		if got := any(c.once.StyleEntries()); !reflect.DeepEqual(got, entries) {
			t.Errorf("%s has the rules %v, want %v", name, got, entries)
		}
	}
}
