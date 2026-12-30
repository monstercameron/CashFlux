// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package duplicates_test

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/duplicates"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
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

func TestSingleKeyShortcutsRespectPreference(t *testing.T) {
	a := example()
	draw := page.Page(a)
	s := webuitest.New(t).Open(t, "/duplicates", "/duplicates?open=wings-2", func(ctx context.Context, rc *router.Context) h.Node {
		design.SetSingleKeysEnabled(ctx, false)
		return draw(ctx, rc)
	}, page.Copy)
	card(s, "DoorDash Wingstop")
	s.DispatchDocumentEventData("keydown", testkit.EventData{Key: "M"})
	s.Flush()
	a.lock.Lock()
	count := len(a.merged)
	a.lock.Unlock()
	if count != 0 {
		t.Fatalf("expected M shortcut to be ignored when single-key shortcuts are disabled, merged %d times", count)
	}
}

func TestDecisionButtonsAppearBeforeComparisonTable(t *testing.T) {
	s := open(t, example(), "/duplicates")
	s.WaitFor("pair card", func() bool { return len(s.QueryAll(`#pair button#merge`)) == 1 && len(s.QueryAll(`#pair table`)) == 1 })
	text := s.QueryAll(`#pair`)[0].Text()
	mergePos := strings.Index(text, "Merge")
	detailPos := strings.Index(text, "Detail")
	if mergePos < 0 || detailPos < 0 || mergePos > detailPos {
		t.Fatalf("decision buttons (pos %d) should appear before comparison table (pos %d)", mergePos, detailPos)
	}
}
