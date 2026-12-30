// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func onDay(day int, cents int64) design.DayAmount {
	return design.DayAmount{Day: time.Date(2026, time.December, day, 0, 0, 0, 0, time.UTC), Amount: money.New(cents, "USD")}
}

func showpiece(t *testing.T, o design.ShowpieceOpts) *webuitest.Screen {
	t.Helper()
	o.ID, o.Title = "piece", kit.Lit("Rent takes most of it")
	return draw(t, webuitest.New(t), func(ctx context.Context) h.Node { return design.Showpiece(ctx, o) })
}

func cash(o design.LineOpts) design.Picture {
	o.Line = rx.Const([]design.DayAmount{onDay(22, 300000), onDay(23, 285000), onDay(24, 285000), onDay(25, 100000)})
	o.Start = rx.Const(money.New(300000, "USD"))
	o.Drops = rx.Const([]design.LineDrop{{Day: onDay(23, 0).Day, Name: "Power", Amount: money.New(15000, "USD")}, {Day: onDay(25, 0).Day, Name: "Rent", Amount: money.New(185000, "USD")}})
	return design.LinePicture(o)
}

func TestLineReadsOutEachDayWithTheArrowKeys(t *testing.T) {
	var opened []string
	s := showpiece(t, design.ShowpieceOpts{Picture: cash(design.LineOpts{}), Choose: func(id string) { opened = append(opened, id) }, ChooseLabel: kit.Lit("Open the day")})
	slider := s.Find("slider", "Rent takes most of it")
	value := func() string { text, _ := slider.Attr("aria-valuetext"); return text }
	if got := value(); got != "Fri, Dec 25: $1,000.00, Rent −$1,850.00" {
		t.Errorf("at rest it says %q", got)
	}
	slider.KeyDown("Home")
	s.Flush()
	if got := value(); got != "Tue, Dec 22: $3,000.00" {
		t.Errorf("Home says %q", got)
	}
	slider.KeyDown("ArrowRight")
	s.Flush()
	if got := value(); got != "Wed, Dec 23: $2,850.00, Power −$150.00" {
		t.Errorf("the next day says %q", got)
	}
	slider.KeyDown("Enter")
	s.Flush()
	s.Press("button", "Open the day")
	if len(opened) != 2 || opened[0] != "20261223" || opened[1] != "20261223" {
		t.Errorf("opened %v", opened)
	}
	slider.KeyDown("Escape")
	s.Flush()
	if got := value(); !strings.HasPrefix(got, "Fri, Dec 25") {
		t.Errorf("Escape goes back to %q", got)
	}
}

// A finger that taps reads out a value, and only a mouse opens the record.
func TestAFingerOnlyPoints(t *testing.T) {
	opened := 0
	s := showpiece(t, design.ShowpieceOpts{Picture: cash(design.LineOpts{}), Choose: func(string) { opened++ }, ChooseLabel: kit.Lit("Open the day")})
	slider := s.Find("slider", "Rent takes most of it")
	slider.KeyDown("Home")
	for i, kind := range []string{"touch", "mouse"} {
		slider.DispatchEventData("pointerdown", testkit.EventData{PointerID: 7, PointerType: kind})
		slider.Click()
		s.Flush()
		if opened != i {
			t.Errorf("after a click with %s it opened %d records", kind, opened)
		}
	}
}

// The way to the link under a picture takes the focus from the picture, by a tap and with Tab. The link
// opens what was pointed at, also where the part at rest cannot be opened or is another one.
func TestTheLinkOpensWhatWasPointedAt(t *testing.T) {
	const first, second, rest = "20261222", "20261223", "20261225"
	for name, leads := range map[string][]string{"the part at rest leads nowhere": {first}, "the part at rest leads somewhere": {first, rest}} {
		var opened []string
		s := showpiece(t, design.ShowpieceOpts{
			Picture: cash(design.LineOpts{}), Choose: func(id string) { opened = append(opened, id) }, ChooseLabel: kit.Lit("Open the day"),
			CanChoose: func(id string) bool { return slices.Contains(leads, id) },
		})
		slider := s.Find("slider", "Rent takes most of it")
		slider.KeyDown("Home")
		slider.DispatchEventData("blur", testkit.EventData{})
		s.Flush()
		s.Press("button", "Open the day")
		if !slices.Equal(opened, []string{first}) {
			t.Errorf("%s: opened %v", name, opened)
		}
		// Nothing holds on to a part that cannot be opened.
		slider.KeyDown("ArrowRight")
		slider.DispatchEventData("blur", testkit.EventData{})
		s.Flush()
		if text, _ := slider.Attr("aria-valuetext"); !strings.HasPrefix(text, "Fri, Dec 25") {
			t.Errorf("%s: after %s it says %q", name, second, text)
		}
	}
}

func TestLineDrawsBesideAnotherOne(t *testing.T) {
	s := showpiece(t, design.ShowpieceOpts{Picture: design.LinePicture(design.LineOpts{
		Line: rx.Const([]design.DayAmount{onDay(1, 90000), onDay(8, 40000), onDay(15, 0)}), Name: kit.Lit("With more"),
		Other: rx.Const([]design.DayAmount{onDay(1, 90000), onDay(8, 60000), onDay(15, 30000), onDay(22, 0)}), OtherName: kit.Lit("As now"),
	})})
	for _, want := range []string{"With more", "As now", "As now $300.00"} {
		if !strings.Contains(s.Text(), want) {
			t.Errorf("%q is missing in %q", want, s.Text())
		}
	}
}

func TestLineFillsTheSpaceBetweenAndSaysAWord(t *testing.T) {
	s := showpiece(t, design.ShowpieceOpts{Picture: design.LinePicture(design.LineOpts{
		Line:  rx.Const([]design.DayAmount{onDay(1, 90000), onDay(8, 40000)}),
		Other: rx.Const([]design.DayAmount{onDay(1, 80000), onDay(8, 60000)}), OtherName: kit.Lit("Paid in"),
		Between: true, Says: func(_ *rx.Track, day time.Time) string {
			if day.Day() == 8 {
				return "You put in $50"
			}
			return ""
		},
	})})
	if above, below := len(s.QueryAll(`path[data-above="true"]`)), len(s.QueryAll(`path[data-above="false"]`)); above != 1 || below != 1 {
		t.Errorf("%d areas above and %d below", above, below)
	}
	if got, _ := s.Find("slider", "Rent takes most of it").Attr("aria-valuetext"); !strings.Contains(got, "You put in $50, Paid in $600.00") {
		t.Errorf("at rest it says %q", got)
	}
}

func TestShowpieceOffersItsNumbers(t *testing.T) {
	s := showpiece(t, design.ShowpieceOpts{Picture: cash(design.LineOpts{})})
	if got := s.QueryAll("summary"); len(got) != 1 || got[0].Text() != "Show the numbers" {
		t.Error("there is no way to the numbers")
	}
}

func TestShowpieceWithoutRecords(t *testing.T) {
	s := showpiece(t, design.ShowpieceOpts{Picture: cash(design.LineOpts{}), IsEmpty: rx.Const(true), Empty: &widgets.EmptyOpts{Title: kit.Lit("Two days make a line")}})
	if !strings.Contains(s.Text(), "Two days make a line") || len(s.QueryAll("svg")) != 0 {
		t.Errorf("it shows %q", s.Text())
	}
}

func TestReasonsAddUpAndCanBeOpened(t *testing.T) {
	var opened string
	s := showpiece(t, design.ShowpieceOpts{Choose: func(id string) { opened = id }, Picture: design.ReasonsPicture(design.ReasonsOpts{
		From: rx.Const(design.Reason{Name: "Nov 30", Amount: money.New(500000, "USD")}), To: rx.Const(design.Reason{Name: "Today", Amount: money.New(540000, "USD")}),
		Reasons: rx.Const([]design.Reason{{ID: "saved", Name: "Money saved", Amount: money.New(60000, "USD")}, {ID: "home", Name: "The home", Amount: money.New(-20000, "USD")}}),
	})})
	for _, want := range []string{"$5,000.00", "+$600.00", "−$200.00", "$5,400.00"} {
		if !strings.Contains(s.Text(), want) {
			t.Errorf("%q is missing in %q", want, s.Text())
		}
	}
	s.Press("button", "The home \u2212\u2060$200.00")
	if opened != "home" || len(s.QueryAll("li button")) != 2 {
		t.Errorf("opened %q; %d buttons", opened, len(s.QueryAll("li button")))
	}
	// Each column but the last hands its level on to the next one.
	if n := len(s.QueryAll("[data-link]")); n != 3 {
		t.Errorf("%d lines between 4 columns", n)
	}
}

func TestPaceSaysWhatTheBarShows(t *testing.T) {
	s := showpiece(t, design.ShowpieceOpts{Choose: func(string) {}, Picture: design.PacePicture(rx.Const([]design.PaceBar{
		{ID: "food", Name: "Groceries", Says: "$38.00 over", Tone: design.Bad, Spent: money.New(63800, "USD"), Limit: money.New(60000, "USD"), Elapsed: 71},
	}))})
	s.Find("button", "Groceries $638.00 of $600.00 $38.00 over")
}

// Two budgets that are far over their limits must not look alike.
func TestPaceTearsOffWhatIsLongerThanThePaper(t *testing.T) {
	bar := func(id string, spent int64) design.PaceBar {
		return design.PaceBar{ID: id, Name: id, Tone: design.Bad, Spent: money.New(spent, "USD"), Limit: money.New(10000, "USD")}
	}
	for name, c := range map[string]struct {
		bars []design.PaceBar
		torn int
	}{
		"both have room": {[]design.PaceBar{bar("food", 25700), bar("films", 22500)}, 0},
		"one is longer":  {[]design.PaceBar{bar("food", 40000), bar("films", 22500)}, 1},
	} {
		s := showpiece(t, design.ShowpieceOpts{Picture: design.PacePicture(rx.Const(c.bars))})
		if n := len(s.QueryAll(`[data-torn="true"]`)); n != c.torn {
			t.Errorf("%s: %d bars are torn, not %d", name, n, c.torn)
		}
	}
}

// A day with many payments must not push the picture down.
func TestADayWithManyPaymentsNamesTwo(t *testing.T) {
	var drops []design.LineDrop
	for _, name := range []string{"Rent", "Power", "Water", "Phone", "Gym"} {
		drops = append(drops, design.LineDrop{Day: onDay(23, 0).Day, Name: name, Amount: money.New(1000, "USD")})
	}
	s := showpiece(t, design.ShowpieceOpts{Picture: design.LinePicture(design.LineOpts{
		Line: rx.Const([]design.DayAmount{onDay(22, 300000), onDay(23, 295000)}), Start: rx.Const(money.New(300000, "USD")), Drops: rx.Const(drops),
	})})
	if got, _ := s.Find("slider", "Rent takes most of it").Attr("aria-valuetext"); got != "Wed, Dec 23: $2,950.00, Rent −$10.00, Power −$10.00, and 3 more" {
		t.Errorf("it says %q", got)
	}
}

// What comes in has a name too, and stands on the line. A day may have both.
func TestLineShowsWhatComesIn(t *testing.T) {
	pay := design.LineDrop{Day: onDay(25, 0).Day, Name: "Paycheck", Amount: money.New(470000, "USD"), Comes: true}
	rent := design.LineDrop{Day: onDay(25, 0).Day, Name: "Rent", Amount: money.New(185000, "USD")}
	s := showpiece(t, design.ShowpieceOpts{Picture: design.LinePicture(design.LineOpts{
		Start: rx.Const(money.New(300000, "USD")), Line: rx.Const([]design.DayAmount{onDay(24, 300000), onDay(25, 585000)}), Drops: rx.Const([]design.LineDrop{rent, pay}),
	})})
	if got, _ := s.Find("slider", "Rent takes most of it").Attr("aria-valuetext"); !strings.HasSuffix(got, "Rent \u2212$1,850.00, Paycheck +$4,700.00") {
		t.Errorf("the day says %q", got)
	}
	if paid, came := len(s.QueryAll(`svg[data-comes="false"]`)), len(s.QueryAll(`svg[data-comes="true"]`)); paid != 1 || came != 1 {
		t.Errorf("%d drops for what is paid and %d for what comes in", paid, came)
	}
}

// A second way of days falls in steps like the first, or it would show money going on days without any payment.
func TestTheOtherWayOfAStepLineFallsInSteps(t *testing.T) {
	s := showpiece(t, design.ShowpieceOpts{Picture: cash(design.LineOpts{Other: rx.Const([]design.DayAmount{onDay(22, 300000), onDay(23, 300000), onDay(24, 285000), onDay(25, 100000)})})})
	of := func(other string) int {
		d, _ := s.QueryAll(`path[data-other="` + other + `"]`)[0].Attr("d")
		return strings.Count(d, "L")
	}
	if first, second := of("false"), of("true"); first == 0 || first != second {
		t.Errorf("the first way has %d turns and the second %d", first, second)
	}
}

func TestLineDrawsAndReadsLikelyRange(t *testing.T) {
	s := showpiece(t, design.ShowpieceOpts{Picture: design.LinePicture(design.LineOpts{
		Whole: true,
		Line:  rx.Const([]design.DayAmount{onDay(1, 100000)}),
		Expected: rx.Const([]design.DayAmount{
			onDay(10, 120000), onDay(20, 150000),
		}),
		Range: rx.Const([]design.DayRange{
			{Day: onDay(1, 0).Day, From: money.New(100000, "USD"), To: money.New(100000, "USD")},
			{Day: onDay(10, 0).Day, From: money.New(90000, "USD"), To: money.New(150000, "USD")},
			{Day: onDay(20, 0).Day, From: money.New(80000, "USD"), To: money.New(210000, "USD")},
		}),
		RangeName: kit.Lit("Likely range"),
	})})
	if bands := s.QueryAll(`path[data-range="likely"]`); len(bands) != 1 {
		t.Fatalf("got %d likely range paths, want 1", len(bands))
	} else if d, _ := bands[0].Attr("d"); d == "" {
		t.Error("likely range path d is empty")
	}
	slider := s.Find("slider", "Rent takes most of it")
	slider.KeyDown("End")
	s.Flush()
	if got, _ := slider.Attr("aria-valuetext"); !strings.Contains(got, "Likely range $800 to $2,100") {
		t.Errorf("slider at end says %q, want likely range", got)
	}
}
