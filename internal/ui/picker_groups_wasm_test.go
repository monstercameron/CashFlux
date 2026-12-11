// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
)

func groupedPickerOptions() []PickerOption {
	return []PickerOption{
		{Value: "chk", Label: "Checking", Group: "Bank accounts"},
		{Value: "sav", Label: "Savings", Group: "Bank accounts"},
		{Value: "visa", Label: "Visa", Group: "Credit cards"},
	}
}

func TestPickerShowsGroupHeadingsThatAreNotOptions(t *testing.T) {
	f := render.New(t)
	renderPickerForTest(f, PickerProps{ID: "acct", Label: "Account", Searchable: true, Options: groupedPickerOptions()})
	f.ByID("acct").Dispatch("onkeydown", render.Event{Key: "ArrowDown"})
	if got := f.ByID("acct-group-0").Text(); got != "Bank accounts" {
		t.Fatalf("first heading = %q, want Bank accounts", got)
	}
	if got := f.ByID("acct-group-1").Text(); got != "Credit cards" {
		t.Fatalf("second heading = %q, want Credit cards", got)
	}
	if got := f.ByID("acct-group-0").Attr("role"); got == "option" {
		t.Fatal("a group heading is exposed as an option")
	}
	if got := f.ByID("acct-option-2").Text(); got != "Visa" {
		t.Fatalf("option 2 = %q, want Visa (headings must not shift option indexes)", got)
	}
	f.ByID("acct-search").Dispatch("oninput", render.Event{Value: "visa"})
	if f.ByID("acct-group-1").Exists() {
		t.Fatal("filtering left a second heading")
	}
	if got := f.ByID("acct-group-0").Text(); got != "Credit cards" {
		t.Fatalf("filtered heading = %q, want only Credit cards", got)
	}
}

func TestPickerClearOptionCommitsEmpty(t *testing.T) {
	var committed []string
	f := render.New(t)
	renderPickerForTest(f, PickerProps{ID: "acct", Label: "Account", ClearLabel: "All accounts", Options: groupedPickerOptions(),
		OnCommit: func(v string) { committed = append(committed, v) }})
	f.ByID("acct").Dispatch("onkeydown", render.Event{Key: "ArrowDown"})
	if got := f.ByID("acct-option-0").Text(); got != "All accounts" {
		t.Fatalf("first option = %q, want All accounts", got)
	}
	f.ByID("acct-option-0").Dispatch("onclick", render.Event{})
	if len(committed) != 1 || committed[0] != "" {
		t.Fatalf("committed %q, want one empty value", committed)
	}
}

func TestPickerDisabledStaysClosed(t *testing.T) {
	f := render.New(t)
	renderPickerForTest(f, PickerProps{ID: "acct", Label: "Account", Searchable: true, Disabled: true, DescribedBy: "acct-hint", Options: groupedPickerOptions()})
	trigger := f.ByID("acct")
	if got := trigger.Attr("aria-describedby"); got != "acct-hint" {
		t.Fatalf("aria-describedby = %q, want acct-hint", got)
	}
	trigger.Dispatch("onkeydown", render.Event{Key: "ArrowDown"})
	trigger.Dispatch("onkeydown", render.Event{Key: "v"})
	trigger.Dispatch("onclick", render.Event{})
	if f.ByID("acct-listbox").Exists() {
		t.Fatal("a disabled picker opened")
	}
}

func TestPickerClassAddsToTriggerStyles(t *testing.T) {
	f := render.New(t)
	renderPickerForTest(f, PickerProps{ID: "acct", Label: "Account", Class: "field extra", Options: groupedPickerOptions()})
	class := " " + f.ByID("acct").Attr("class") + " "
	for _, want := range []string{" cf-picker-trigger ", " field ", " extra "} {
		if !strings.Contains(class, want) {
			t.Fatalf("trigger class %q is missing %q", class, strings.TrimSpace(want))
		}
	}
}
