// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package duplicates_test

import (
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestTransferWarningIDsAreUniquePerAccount(t *testing.T) {
	a := example()
	a.compare = func(c *duplicates.Comparison) {
		c.Effects = []duplicates.Effect{
			{AccountID: "acct-1", Account: "Checking", Case: duplicates.Holds, Reopens: time.Date(2026, time.June, 30, 0, 0, 0, 0, time.UTC)},
			{AccountID: "acct-2", Account: "Savings", Case: duplicates.Holds, Reopens: time.Date(2026, time.June, 30, 0, 0, 0, 0, time.UTC)},
		}
	}
	s := open(t, a, "/duplicates")
	var ids []string
	s.WaitFor("both unique warning actions", func() bool {
		ids = nil
		for _, el := range s.QueryAll(`#pair [data-notice] a`) {
			if el.Text() == "See statement" {
				id, _ := el.Attr("id")
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			for _, el := range s.QueryAll(`#pair [data-notice] button`) {
				if el.Text() == "See statement" {
					id, _ := el.Attr("id")
					ids = append(ids, id)
				}
			}
		}
		return len(ids) == 2
	})
	if ids[0] == "" || ids[1] == "" || ids[0] == ids[1] {
		t.Fatalf("expected two distinct non-empty IDs, got %q", ids)
	}
}

func TestOnlyOneLiveRegionInComparisonPanel(t *testing.T) {
	s := open(t, example(), "/duplicates")
	s.WaitFor("pair card", func() bool { return len(s.QueryAll(`#pair`)) == 1 })
	if live := s.QueryAll(`#pair [aria-live="polite"]`); len(live) != 1 {
		t.Fatalf("got %d aria-live=\"polite\" regions in #pair, want 1", len(live))
	}
}

func TestKeptAskAgainHasEntityLabelAndMinIntCardNoPanic(t *testing.T) {
	a := example()
	a.page = func(p *duplicates.Page) {
		p.Kept[0].Amount = money.New(math.MinInt64, "USD")
	}
	s := open(t, a, "/duplicates")
	s.WaitFor("kept group button", has(s, "Kept as separate"))
	s.Press("button", "Kept as separate 1")
	s.WaitFor("ask again aria-label", func() bool {
		return len(s.QueryAll(`button[aria-label="Ask again: Metro fare"]`)) == 1
	})
}
