// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func strip(chosen rx.Getter[time.Time]) design.Picture {
	return design.StripPicture(design.StripOpts{Month: rx.Const(onDay(1, 0).Day), Today: rx.Const(onDay(22, 0).Day), Chosen: chosen, Days: rx.Const([]design.StripDay{
		{Day: onDay(3, 0).Day, Amount: money.New(4000, "USD"), Note: "2 transactions"},
		{Day: onDay(10, 0).Day, Amount: money.New(120000, "USD")},
		{Day: onDay(12, 0).Day, Amount: money.Zero("USD"), Open: "No exchange rate for CHF"},
	})})
}

func TestStripReadsOutEachDay(t *testing.T) {
	var opened []string
	s := showpiece(t, design.ShowpieceOpts{Picture: strip(nil), Choose: func(id string) { opened = append(opened, id) }, ChooseLabel: kit.Lit("Show this day")})
	slider := s.Find("slider", "Rent takes most of it")
	says := func(want string) {
		t.Helper()
		if got, _ := slider.Attr("aria-valuetext"); got != want {
			t.Errorf("it says %q, not %q", got, want)
		}
	}
	says("Thu, Dec 10: $1,200.00") // the day with the most
	for range 7 {
		slider.KeyDown("ArrowLeft")
		s.Flush()
	}
	says("Thu, Dec 3: $40.00, 2 transactions")
	slider.KeyDown("ArrowLeft")
	s.Flush()
	says("Wed, Dec 2: $0.00")
	slider.KeyDown("ArrowRight")
	s.Flush()
	slider.KeyDown("Enter")
	if len(opened) != 1 || !design.DayOfPart(opened[0]).Equal(onDay(3, 0).Day) {
		t.Errorf("opened %v", opened)
	}
	for range 9 {
		slider.KeyDown("ArrowRight")
		s.Flush()
	}
	says("Sat, Dec 12: No exchange rate for CHF")
}

func TestStripDrawsEveryDay(t *testing.T) {
	s := showpiece(t, design.ShowpieceOpts{Picture: strip(rx.Const(onDay(3, 0).Day))})
	for query, want := range map[string]int{"[data-day]": 31, `[data-later="true"]`: 9, "[data-open]": 1, `[data-chosen="true"]`: 1} {
		if got := len(s.QueryAll(query)); got != want {
			t.Errorf("%d of %s, not %d", got, query, want)
		}
	}
	if got, _ := s.Find("slider", "Rent takes most of it").Attr("aria-valuetext"); got != "Thu, Dec 3: $40.00, 2 transactions" {
		t.Errorf("the chosen day is not read out, but %q", got)
	}
}

// A stretch of weeks may cross into another month, and what has no amount is counted.
func TestStripCountsWhatHappenedInSomeWeeks(t *testing.T) {
	first := time.Date(2026, time.November, 25, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 0, 27)
	var days []design.StripDay
	for i := range 28 {
		days = append(days, design.StripDay{Day: first.AddDate(0, 0, i), Value: "No changes"})
	}
	days[5].Count, days[5].Value, days[5].Note = 6, "6 changes", "4 by you"
	s := showpiece(t, design.ShowpieceOpts{Picture: design.StripPicture(design.StripOpts{From: rx.Const(first), To: rx.Const(last), Today: rx.Const(last), Days: rx.Const(days)})})
	slider := s.Find("slider", "Rent takes most of it")
	if got, _ := slider.Attr("aria-valuetext"); got != "Mon, Nov 30: 6 changes, 4 by you" {
		t.Errorf("it rests on %q", got)
	}
	slider.KeyDown("ArrowRight")
	s.Flush()
	if got, _ := slider.Attr("aria-valuetext"); got != "Tue, Dec 1: No changes" {
		t.Errorf("the next day is %q", got)
	}
	cells := s.QueryAll("[data-day]")
	if len(cells) != 28 || cells[0].Text() != "25" || cells[6].Text() != "Dec" {
		t.Errorf("%d days", len(cells))
	}
}

func TestStripMemoizesPerMonthReadsAcrossCells(t *testing.T) {
	chosenSig := rx.New(time.Time{})
	todaySig := rx.New(onDay(22, 0).Day)
	var chosenCalls, todayCalls atomic.Int32
	pic := design.StripPicture(design.StripOpts{
		Month:  rx.Const(onDay(1, 0).Day),
		Today:  func(t *rx.Track) time.Time { todayCalls.Add(1); return todaySig.Get(t) },
		Chosen: func(t *rx.Track) time.Time { chosenCalls.Add(1); return chosenSig.Get(t) },
		Days: rx.Const([]design.StripDay{
			{Day: onDay(3, 0).Day, Amount: money.New(4000, "USD")},
		}),
	})
	s := showpiece(t, design.ShowpieceOpts{Picture: pic})
	if len(s.QueryAll("[data-day]")) != 31 {
		t.Fatalf("expected 31 day cells")
	}
	chosenCalls.Store(0)
	todayCalls.Store(0)
	chosenSig.Set(onDay(3, 0).Day)
	todaySig.Set(onDay(25, 0).Day)
	s.WaitFor("chosen day", func() bool { return len(s.QueryAll(`[data-chosen="true"]`)) == 1 })
	if got := todayCalls.Load(); got != 1 {
		t.Errorf("Today getter ran %d times for 31 cells, want 1", got)
	}
	// Chosen is read once by draw's memo and once by stage.rest (at most 2, not 31).
	if got := chosenCalls.Load(); got > 2 {
		t.Errorf("Chosen getter ran %d times for 31 cells, want <= 2", got)
	}
}
