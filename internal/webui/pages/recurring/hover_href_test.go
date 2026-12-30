// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/recurring"
)

func TestDrawerLinksStripStaleQueryParams(t *testing.T) {
	t.Run("bill link inside day drawer sets its own due= and strips stale params", func(t *testing.T) {
		app := household(t, 2_380_00, bills()...)
		s := open(t, app, "/recurring?open=day&due=2026-03-23&title=stale")
		s.WaitFor("day drawer open", has(s, "Monday, March 23", "Netflix"))

		link := s.Find("link", "Netflix")
		href, _ := link.Attr("href")
		if strings.Contains(href, "title=stale") || !strings.Contains(href, "due=2026-03-23") {
			t.Fatalf("Netflix link inside day drawer = %q, want due=2026-03-23 without stale title=", href)
		}
		s.User.Click(link)
		s.WaitFor("netflix drawer open", has(s, "Netflix is $17.99 every month."))
		q := s.Router().Location(rx.Untracked()).RawQuery
		vals, _ := url.ParseQuery(q)
		if vals.Has("title") || vals.Get("open") != "netflix" || vals.Get("due") != "2026-03-23" {
			t.Fatalf("after clicking Netflix in day drawer, query = %q, want open=netflix&due=2026-03-23 without title=", q)
		}
	})

	t.Run("finding link inside check drawer drops open=check", func(t *testing.T) {
		app := household(t, 2_380_00, bills()...)
		rev := recurring.Review{
			Count: 1,
			Found: []recurring.Found{{
				Signature: "sig-beacon", Name: "Beacon Bank", Certainty: recurring.Likely,
				Amount: usd(9_50), Low: usd(9_50), High: usd(9_50),
				Rhythm: "monthly", Cadence: domain.CadenceMonthly, Day: 17, Count: 3,
				AccountID: "checking", First: day(1, 17), Last: day(3, 17),
				Charges: []recurring.Seen{{TransactionID: "c1", Payee: "Beacon Bank", Day: day(3, 17), Amount: usd(9_50)}},
			}},
		}
		api := dupFindingsAPI{API: recurring.New(app.Kernel), rev: rev}
		s := app.Open(t, "/recurring", "/recurring?open=check", page.Page(api), page.Copy)
		s.WaitFor("check drawer open", has(s, "Beacon Bank"))

		link := s.Find("link", "Beacon Bank")
		href, _ := link.Attr("href")
		if strings.Contains(href, "open=check") {
			t.Fatalf("Beacon Bank link inside check drawer kept stale open=check: %q", href)
		}
		s.User.Click(link)
		s.WaitFor("found drawer open", has(s, "Payments"))
		q := s.Router().Location(rx.Untracked()).RawQuery
		vals, _ := url.ParseQuery(q)
		if vals.Has("open") || vals.Get("found") == "" {
			t.Fatalf("after clicking Beacon Bank in check drawer, query = %q, want found= without open=", q)
		}
	})
}

func TestHoverRowThenClickOpenButtonOpensThatDay(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	s := open(t, app, "/recurring")
	s.WaitFor("rent row", has(s, "Rent"))

	rows := s.QueryAll(`[data-row="rent 20260401"]`)
	if len(rows) == 0 {
		t.Fatalf("rent row not found")
	}
	row := rows[0]
	row.DispatchEventData("pointerover", testkit.EventData{PointerType: "mouse"})
	s.Flush()
	s.WaitFor("open button names Apr 1", has(s, "Open Apr 1"))

	// Moving off the row list before clicking the button clears Pointed, which used to flip back to lowest day.
	if lists := s.QueryAll(`[aria-label="Coming up"]`); len(lists) > 0 {
		lists[0].DispatchEventData("pointerleave", testkit.EventData{PointerType: "mouse"})
	} else {
		row.DispatchEventData("pointerleave", testkit.EventData{PointerType: "mouse"})
	}
	s.Flush()
	btn := s.Find("button", "Open Apr 1")
	if btn == nil {
		t.Fatalf("button changed label away from 'Open Apr 1' after pointerleave: %s", s.Text())
	}
	s.User.Click(btn)
	s.WaitFor("Apr 1 day drawer opened", has(s, "Wednesday, April 1"))
	if q := s.Router().Location(rx.Untracked()).RawQuery; !strings.Contains(q, "due=2026-04-01") {
		t.Fatalf("clicked Open Apr 1, got query %q, want due=2026-04-01", q)
	}
}

func TestHoverRowThenLeaveWhenTodayHasNoBillsKeepsOpenButtonVisible(t *testing.T) {
	// Today (Mar 18, $2,380) is the lowest day (paycheck +$2,000 arrives Mar 20, rent -$1,400 on Apr 1 leaves $2,980)
	// and has no bill due on it, so o.leads(today) is false.
	app := household(t, 2_380_00, item("pay", "Paycheck", 2_000_00, day(3, 20)), item("rent", "Rent", -1_400_00, day(4, 1)))
	s := open(t, app, "/recurring")
	s.WaitFor("rent row", has(s, "Rent"))
	if hidden := s.QueryAll(`[data-showpiece="cash"] [data-hidden="true"]`); len(hidden) != 1 {
		t.Fatalf("expected Open button hidden at rest when Today has no bills, got %d hidden (text=%s)", len(hidden), s.Text())
	}

	rows := s.QueryAll(`[data-row="rent 20260401"]`)
	if len(rows) == 0 {
		t.Fatalf("rent row not found")
	}
	row := rows[0]
	row.DispatchEventData("pointerover", testkit.EventData{PointerType: "mouse"})
	s.Flush()
	s.WaitFor("open button names Apr 1", has(s, "Open Apr 1"))
	if hidden := s.QueryAll(`[data-showpiece="cash"] [data-hidden="true"]`); len(hidden) != 0 {
		t.Fatalf("expected Open Apr 1 visible during hover")
	}

	// Dispatch pointerleave on the rows root ([data-menus]) where o.pointing() listens, clearing Pointed.
	roots := s.QueryAll(`[data-menus]`)
	if len(roots) == 0 {
		t.Fatalf("rows root [data-menus] not found")
	}
	roots[0].DispatchEventData("pointerleave", testkit.EventData{PointerType: "mouse"})
	s.Flush()
	if pointed := s.QueryAll(`[data-pointed="true"]`); len(pointed) != 0 {
		t.Fatalf("expected pointed row to clear on pointerleave, still got %d", len(pointed))
	}
	if hidden := s.QueryAll(`[data-showpiece="cash"] [data-hidden="true"]`); len(hidden) > 0 {
		t.Fatalf("Open Apr 1 button became hidden (data-hidden=true) after leaving Coming up list")
	}
	btn := s.Find("button", "Open Apr 1")
	if btn == nil {
		t.Fatalf("button changed label away from 'Open Apr 1' after pointerleave: %s", s.Text())
	}
	s.User.Click(btn)
	s.WaitFor("Apr 1 day drawer opened", has(s, "Wednesday, April 1"))
	if q := s.Router().Location(rx.Untracked()).RawQuery; !strings.Contains(q, "due=2026-04-01") {
		t.Fatalf("clicked Open Apr 1, got query %q, want due=2026-04-01", q)
	}
}
