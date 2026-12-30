// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// open draws a part that needs the address, and shows the address and the days under it.
func open(t *testing.T, address string, part func(context.Context, *router.Context) h.Node) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/part", "/part"+address, func(ctx context.Context, rc *router.Context) h.Node {
		return h.Div(part(ctx, rc), h.P(h.ID("address"), h.Text(func(t *rx.Track) string { return rc.Location(t).RawQuery })))
	}, i18n.Catalog{})
}

func address(s *webuitest.Screen) string { return s.QueryAll("#address")[0].Text() }

func TestPeriodStepsThroughTheAddress(t *testing.T) {
	today := rx.Const(time.Date(2026, time.March, 14, 0, 0, 0, 0, time.UTC))
	for _, c := range []struct {
		name, start    string
		years, written bool
		shows, press   string
		then, thenAddr string
	}{
		{name: "the current month has no word", shows: "March 2026", press: "Previous month", then: "February 2026", thenAddr: "month=2026-02"},
		{name: "back to the current month", start: "?month=2026-02", shows: "February 2026", press: "Next month", then: "March 2026"},
		{name: "over the end of a year", start: "?month=2026-12", shows: "December 2026", press: "Next month", then: "January 2027", thenAddr: "month=2027-01"},
		{name: "an unreadable month", start: "?month=soon", shows: "March 2026", press: "Next month", then: "April 2026", thenAddr: "month=2026-04"},
		{name: "years", years: true, start: "?year=2024", shows: "2024", press: "Previous year", then: "2023", thenAddr: "year=2023"},
		{name: "back to the current year", years: true, start: "?year=2025", shows: "2025", press: "Next year", then: "2026"},
		{name: "the current year is written", years: true, written: true, start: "?year=2025", shows: "2025", press: "Next year", then: "2026", thenAddr: "year=2026"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := open(t, c.start, func(ctx context.Context, rc *router.Context) h.Node {
				return design.Period(ctx, rc, design.PeriodOpts{Today: today, Years: c.years, AlwaysWritten: c.written})
			})
			s.Find("button", c.press)
			if got := s.QueryAll("[aria-live]")[0].Text(); got != c.shows {
				t.Errorf("shows %q, want %q", got, c.shows)
			}
			s.Press("button", c.press)
			s.WaitFor(c.then, func() bool { return s.QueryAll("[aria-live]")[0].Text() == c.then })
			if got := address(s); got != c.thenAddr {
				t.Errorf("address %q, want %q", got, c.thenAddr)
			}
		})
	}
}

func TestPeriodDaysIncludeBothEnds(t *testing.T) {
	today := rx.Const(time.Date(2028, time.February, 29, 0, 0, 0, 0, time.UTC))
	for _, c := range []struct {
		address  string
		years    bool
		from, to string
	}{
		{"", false, "2028-02-01", "2028-02-29"},
		{"?month=2027-02", false, "2027-02-01", "2027-02-28"},
		{"", true, "2028-01-01", "2028-12-31"},
		{"?month=0001-01", false, "2028-02-01", "2028-02-29"},
		{"?month=1899-12", false, "2028-02-01", "2028-02-29"},
		{"?month=2200-12", false, "2200-12-01", "2200-12-31"},
		{"?year=2201", true, "2028-01-01", "2028-12-31"},
	} {
		s := open(t, c.address, func(ctx context.Context, rc *router.Context) h.Node {
			days := design.PeriodDays(rc, design.PeriodOpts{Today: today, Years: c.years})
			return h.P(h.ID("days"), h.Text(func(t *rx.Track) string {
				return days(t).From.Format(time.DateOnly) + " " + days(t).To.Format(time.DateOnly)
			}))
		})
		s.WaitFor("the days", func() bool { return len(s.QueryAll("#days")) == 1 })
		if got := s.QueryAll("#days")[0].Text(); got != c.from+" "+c.to {
			t.Errorf("%q: got %s, want %s to %s", c.address, got, c.from, c.to)
		}
	}
}

func TestMemberFilter(t *testing.T) {
	ana, ben := design.MemberChoice{ID: "ana", Name: "Ana"}, design.MemberChoice{ID: "ben", Name: "Ben"}
	draw := func(members ...design.MemberChoice) func(context.Context, *router.Context) h.Node {
		return func(ctx context.Context, rc *router.Context) h.Node {
			return design.MemberFilter(ctx, rc, rx.Const(members))
		}
	}
	t.Run("chooses in the address", func(t *testing.T) {
		s := open(t, "?month=2026-02", draw(ana, ben))
		s.Find("combobox", "Whose").Change("ben")
		s.WaitFor("the address", func() bool { return address(s) == "month=2026-02&member=ben" })
	})
	t.Run("needs two members", func(t *testing.T) {
		s := open(t, "", draw(ana))
		s.WaitFor("the page", func() bool { return len(s.QueryAll("#address")) == 1 })
		if len(s.QueryAll("select")) != 0 {
			t.Error("one member has nobody to choose")
		}
	})
	t.Run("forgets somebody who left", func(t *testing.T) {
		s := open(t, "?member=caro", draw(ana))
		s.WaitFor("the address", func() bool { return len(s.QueryAll("#address")) == 1 && address(s) == "" })
	})
}

// TestPeriodKeysIgnoredWhileAnyDrawerIsOpen pins budgets-1 look F2: [ and ] must do nothing while
// any design.Drawer is open, not only when ?open= is set.
func TestPeriodKeysIgnoredWhileAnyDrawerIsOpen(t *testing.T) {
	today := rx.Const(time.Date(2026, time.March, 14, 0, 0, 0, 0, time.UTC))
	s := open(t, "?edit=food", func(ctx context.Context, rc *router.Context) h.Node {
		return h.Div(
			design.Period(ctx, rc, design.PeriodOpts{Today: today}),
			design.Drawer(ctx, design.DrawerOpts{
				Key: func(t *rx.Track) string {
					if v := rc.Query(t, "edit"); v != "" {
						return "edit=" + v
					}
					return ""
				},
				Close: func() { rc.SetQuery("edit", "") },
				Title: func(string) kit.Text { return kit.Lit("Edit") },
				Body:  func(context.Context, string, func()) h.Node { return h.P(h.T("Form")) },
			}),
		)
	})
	s.WaitFor("drawer open", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 1 })
	s.DispatchDocumentEventData("keydown", testkit.EventData{Key: "["})
	s.Rest()
	if got := s.Router().PeekQuery("month"); got != "" {
		t.Errorf("pressing [ while ?edit=food drawer is open changed month to %q, want empty", got)
	}
}
