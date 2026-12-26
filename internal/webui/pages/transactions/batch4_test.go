// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"

	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
)

func TestEmptySearchAnnouncedPolitely(t *testing.T) {
	s := open(t, page.Example(), "/transactions?q=nobody")
	s.WaitFor("empty search", has(s, "Nothing found for “nobody”"))
	found := false
	for _, el := range s.QueryAll(`[role="status"]`) {
		live, _ := el.Attr("aria-live")
		if live == "polite" && strings.Contains(el.Text(), "Nothing found for “nobody”") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected polite status region around empty search state: %s", s.HTML())
	}
}

func TestTableUsualOrderNote(t *testing.T) {
	s := wide(t, page.Example(), "/transactions")
	s.WaitFor("usual order note", has(s, "Payments that need a category are listed first."))
	s = wide(t, page.Example(), "/transactions?sort=day")
	s.WaitFor("table sorted by day", has(s, "Greenleaf Foods"))
	if strings.Contains(s.Text(), "Payments that need a category are listed first.") {
		t.Error("usual order note should not appear when explicitly sorted by day")
	}
}

func TestSplitRemoveLabelsNumbered(t *testing.T) {
	s := open(t, page.Example(), "/transactions?split=warehouse")
	s.WaitFor("split drawer", has(s, "Split $184.60"))
	if len(s.QueryAll(`button[aria-label="Remove part 1"]`)) != 1 ||
		len(s.QueryAll(`button[aria-label="Remove part 2"]`)) != 1 {
		t.Errorf("expected numbered remove buttons in split drawer: %s", s.HTML())
	}
}

func TestFilterDrawerCategoryOpensOnClick(t *testing.T) {
	s := open(t, page.Example(), "/transactions?open=filters")
	s.WaitFor("category filter", func() bool { return len(s.QueryAll(`#filter-category`)) == 1 })
	input := s.QueryAll(`#filter-category`)[0]
	controls, _ := input.Attr("aria-controls")
	toggles := s.QueryAll(`button[aria-controls="` + controls + `"]`)
	if len(toggles) != 1 {
		t.Fatalf("expected 1 chevron toggle button for Category filter, got %d", len(toggles))
	}
	s.User.Click(toggles[0])
	s.WaitFor("dropdown open", func() bool {
		exp, _ := input.Attr("aria-expanded")
		return exp == "true" && len(s.QueryAll(`[role="option"]`)) > 0
	})
}
