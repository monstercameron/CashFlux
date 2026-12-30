// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func TestRecordDrawerOrderButtonsAndGlyphs(t *testing.T) {
	f := examples()
	f.record = func(d *transactions.Details) {
		d.CategoryIcon = "groceries"
		d.Belongs = []transactions.Belongs{{Kind: transactions.LinkEvent, RecordID: "party", Name: "Party"}}
	}
	s := open(t, f, "/transactions?open=foods")
	s.WaitFor("the record", has(s, "Details", "This shop", "Belongs to", "Receipts"))

	// Order: Details, This shop, Belongs to, Receipts.
	var headings []string
	for _, h := range s.QueryAll("[role=dialog] h3") {
		headings = append(headings, strings.TrimSpace(h.Text()))
	}
	want := []string{"Details", "This shop", "Belongs to", "Receipts"}
	if strings.Join(headings, "|") != strings.Join(want, "|") {
		t.Fatalf("section order = %v, want %v", headings, want)
	}

	// Buttons: Edit, Change category, More (at most two buttons plus More).
	var rowBtns []string
	for _, b := range s.QueryAll("[role=dialog] [data-button-row] button") {
		rowBtns = append(rowBtns, strings.TrimSuffix(strings.TrimSpace(b.Text()), "▾"))
	}
	if got, want := strings.Join(rowBtns, "|"), "Edit|Change category|More"; got != want {
		t.Errorf("button row = %q, want %q", got, want)
	}

	// Glyphs appear in Details and This shop table.
	if n := len(s.QueryAll(`[role=dialog] dl [data-category-sign="groceries"]`)); n != 1 {
		t.Errorf("Details groceries glyph count = %d, want 1", n)
	}
	if n := len(s.QueryAll(`[role=dialog] table [data-category-sign="groceries"]`)); n < 1 {
		t.Errorf("This shop table groceries glyph count = %d, want >= 1", n)
	}

	// One close button (the drawer's own header button).
	closeCount := 0
	for _, b := range s.QueryAll("[role=dialog] button") {
		label, _ := b.Attr("aria-label")
		if strings.TrimSpace(b.Text()) == "Close" || strings.HasPrefix(label, "Close") {
			closeCount++
		}
	}
	if closeCount != 1 {
		t.Errorf("close button count = %d, want 1", closeCount)
	}

	// "Show all 12" sits in This shop's heading line and navigates to ?shop=...&months=12.
	headBtns := s.QueryAll("[role=dialog] section [data-section-head] button")
	if len(headBtns) != 1 || !strings.Contains(headBtns[0].Text(), "Show all 12") {
		t.Fatalf("expected Show all 12 in heading line, got %v", headBtns)
	}
	headBtns[0].Click()
	s.WaitFor("shop filter", func() bool {
		return strings.Contains(s.Text(), "Greenleaf Foods") && len(s.QueryAll("[role=dialog]")) == 0
	})
}

func TestRecordDrawerSplitInMoreWorks(t *testing.T) {
	s := open(t, examples(), "/transactions?open=foods")
	s.WaitFor("the record", has(s, "Change category", "More"))
	s.QueryAll("[role=dialog] [data-button-row] button[aria-haspopup=menu]")[0].Click()
	items := s.QueryAll(`[role="menuitem"]`)
	foundSplit := false
	for _, el := range items {
		if strings.Contains(el.Text(), "Split") {
			foundSplit = true
			break
		}
	}
	if !foundSplit {
		var got []string
		for _, el := range items {
			got = append(got, el.Text())
		}
		t.Fatalf("Split missing from More menu, got %v", got)
	}
	if len(s.QueryAll(`[role="menuitem"] [data-entry-sign] svg`)) < 1 {
		t.Error("expected Split menu entry to keep its glyph")
	}
	s.Press("menuitem", "Split")
	s.WaitFor("split drawer", has(s, "Split $42.10", "Save split"))
}

func TestRecordDrawerSplitTakesPlaceWithoutCategory(t *testing.T) {
	f := examples()
	f.record = func(d *transactions.Details) {
		d.CategoryID, d.Category, d.NoCategory, d.Waiting = "", "", true, true
	}
	s := open(t, f, "/transactions?open=foods")
	s.WaitFor("split button", has(s, "Edit", "Split", "More"))
	if strings.Contains(s.Text(), "Change category") {
		t.Error("unexpected Change category when payment has no category")
	}
}

func TestRecordDrawerPhoneUsesRows(t *testing.T) {
	s := phoneOpen(t, examples(), "/transactions?open=foods")
	s.WaitFor("this shop", has(s, "This shop", "−$38.40"))
	if n := len(s.QueryAll("[role=dialog] table")); n != 0 {
		t.Errorf("phone drawer rendered %d tables, want 0", n)
	}
}
