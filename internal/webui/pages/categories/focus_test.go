// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package categories_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func focusedText(s *webuitest.Screen) string {
	id := s.FocusedID()
	if id == "" {
		return ""
	}
	if els := s.QueryAll("#" + id); len(els) > 0 {
		return strings.TrimSpace(els[0].Text())
	}
	return ""
}

func TestAddSubcategoryUnfoldsParentAndFocusesNewRow(t *testing.T) {
	f := examples()
	s := open(t, f, "/categories")
	s.WaitFor("list", has(s, "Food"))
	s.Press("button", "More for Food")
	s.Press("menuitem", "Add a category in it")
	s.WaitFor("add form", has(s, "Add category"))
	s.Fill("Name", "Snacks")
	press(s, "Add category")
	s.WaitFor("drawer closed", func() bool { return len(s.QueryAll("form")) == 0 })
	s.WaitFor("parent unfolded and new row visible", func() bool {
		return slices.Contains(s.Router().QueryAll(rx.Untracked(), "in"), "food") && strings.Contains(s.Text(), "Snacks")
	})
	s.WaitFor("focus on new row title", func() bool { return focusedText(s) == "Snacks" })
}

func TestMergeFocusesTargetRowTitle(t *testing.T) {
	f := examples()
	s := open(t, f, "/categories")
	s.WaitFor("list", has(s, "Getting around"))
	s.Press("button", "Merge them: Gas")
	s.WaitFor("merge form", has(s, "Everything in Gas moves"))
	press(s, "Merge")
	s.WaitFor("drawer closed", func() bool { return len(s.QueryAll("form")) == 0 })
	s.WaitFor("focus on target row title", func() bool { return focusedText(s) == "Gas" })
}

func TestDeleteFocusesNextRowTitle(t *testing.T) {
	f := examples()
	s := open(t, f, "/categories")
	s.WaitFor("list", has(s, "Pets"))
	s.Press("button", "More for Pets")
	s.Press("menuitem", "Delete")
	s.WaitFor("Pets deleted", func() bool { return len(told(f, &f.removed)) == 1 })
	s.WaitFor("focus on next row title", func() bool { return focusedText(s) == "Skiing in Switzerland" })
}

func TestSearchChangeDropsPendingRowFocus(t *testing.T) {
	f := examples()
	s := open(t, f, "/categories?q=zzz")
	s.WaitFor("no match", has(s, "No category is called “zzz”"))
	s.Press("button", "Add category")
	s.WaitFor("add form", has(s, "Add category"))
	s.Fill("Name", "Groceries")
	press(s, "Add category")
	s.WaitFor("drawer closed", func() bool { return len(s.QueryAll("form")) == 0 })

	s.Router().Navigate("/categories?q=gro")
	s.WaitFor("search shows Groceries", has(s, "Groceries"))
	s.Flush()
	if got := focusedText(s); got == "Groceries" {
		t.Fatalf("pending focus from earlier add stole focus after search changed: focused %q", got)
	}
}
