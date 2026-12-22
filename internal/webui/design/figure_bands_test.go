// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// chosenDays is a page that keeps the chosen stretch.
type chosenDays struct{ from, to *rx.Signal[time.Time] }

func (c chosenDays) stretch() *design.Stretch {
	return &design.Stretch{From: c.from.Get, To: c.to.Get, Choose: func(from, to time.Time) { c.from.Set(from); c.to.Set(to) }}
}

func noDaysChosen() chosenDays { return chosenDays{rx.New(time.Time{}), rx.New(time.Time{})} }

func (c chosenDays) says() string {
	if c.from.Peek().IsZero() {
		return ""
	}
	return c.from.Peek().Format("Jan 2") + " " + c.to.Peek().Format("Jan 2")
}

func worth(stretch *design.Stretch) design.Picture {
	usd := func(dollars int64) money.Money { return money.New(dollars*100, "USD") }
	var points []design.SidesPoint
	for i, owe := range []int64{40, 30, 20, 10} {
		points = append(points, design.SidesPoint{Day: onDay(22+i, 0).Day, Up: usd(100), Down: usd(owe), Line: usd(100 - owe)})
	}
	return design.SidesPicture(design.SidesOpts{
		Points: rx.Const(points), UpName: kit.Lit("Owned"), DownName: kit.Lit("Owed"), LineName: kit.Lit("Net worth"), Stretch: stretch,
		Marks: rx.Const([]design.LineMark{{Day: onDay(24, 0).Day, Text: "Car paid off"}}),
	})
}

func TestSidesReadOutBothSides(t *testing.T) {
	s := showpiece(t, design.ShowpieceOpts{Picture: worth(nil)})
	slider := s.Find("slider", "Rent takes most of it")
	slider.KeyDown("ArrowLeft")
	s.Flush()
	if got, _ := slider.Attr("aria-valuetext"); got != "Dec 24, 2026: $80.00, Car paid off, Owned $100.00, Owed $20.00" {
		t.Errorf("the day with the mark says %q", got)
	}
	for _, name := range []string{"Owned", "Owed", "Net worth"} {
		if !strings.Contains(s.Text(), name) {
			t.Errorf("the drawing does not name %s", name)
		}
	}
	if n := len(s.QueryAll("[data-band]")); n != 2 {
		t.Errorf("%d bands", n)
	}
}

func TestStretchWithShiftAndTheArrowKeys(t *testing.T) {
	c := noDaysChosen()
	s := showpiece(t, design.ShowpieceOpts{Picture: worth(c.stretch())})
	slider := s.Find("slider", "Rent takes most of it")
	slider.DispatchEventData("keydown", testkit.EventData{Key: "ArrowLeft", ShiftKey: true})
	s.Flush()
	slider.DispatchEventData("keydown", testkit.EventData{Key: "ArrowLeft", ShiftKey: true})
	s.Flush()
	if got := c.says(); got != "Dec 23 Dec 25" {
		t.Fatalf("two steps back choose %q", got)
	}
	if len(s.QueryAll("[data-stretch]")) != 1 {
		t.Error("the stretch is not drawn")
	}
	slider.KeyDown("Escape")
	s.Flush()
	if got := c.says(); got != "" {
		t.Errorf("Escape leaves %q", got)
	}
}

func TestStretchOfADayThatHasGoneIsNotDrawn(t *testing.T) {
	c := noDaysChosen()
	c.from.Set(onDay(1, 0).Day)
	c.to.Set(onDay(24, 0).Day)
	s := showpiece(t, design.ShowpieceOpts{Picture: worth(c.stretch())})
	if n := len(s.QueryAll("[data-stretch]")); n != 0 {
		t.Errorf("it is drawn %d times", n)
	}
}

func TestStretchCanBeTakenAway(t *testing.T) {
	c := noDaysChosen()
	s := showpiece(t, design.ShowpieceOpts{Picture: worth(c.stretch())})
	if !strings.Contains(s.Text(), "Drag across the picture") {
		t.Error("nothing says how to choose")
	}
	c.from.Set(onDay(22, 0).Day)
	c.to.Set(onDay(24, 0).Day)
	s.Flush()
	if !strings.Contains(s.Text(), "Dec 22, 2026 to Dec 24, 2026") || !strings.Contains(s.Text(), "It was $60.00 at the start") {
		t.Errorf("the choice is not said: %q", s.Text())
	}
	s.Press("button", "Show all of it")
	if got := c.says(); got != "" {
		t.Errorf("%q is still chosen", got)
	}
}

// The way without the slider keeps the paper as wide as it needs, and is read out beside the other.
func TestBandsBesideAnotherWay(t *testing.T) {
	way := func(left ...int64) []design.DayAmount {
		var out []design.DayAmount
		for i, amount := range left {
			out = append(out, design.DayAmount{Day: time.Date(2026, time.January+time.Month(i), 1, 0, 0, 0, 0, time.UTC), Amount: money.New(amount, "USD")})
		}
		return out
	}
	s := showpiece(t, design.ShowpieceOpts{Picture: design.BandsPicture(design.BandsOpts{
		Line: rx.Const(way(9000, 4000, 0)), Other: rx.Const(way(9000, 7000, 5000, 3000, 0)), OtherName: kit.Lit("As now"), Today: way(0, 0)[1].Day,
		Bands: rx.Const([]design.TimeBand{{ID: "car", Name: "Car loan", Amounts: []money.Money{money.New(9000, "USD"), money.New(4000, "USD"), money.New(0, "USD")}}}),
	})})
	says, _ := s.Find("slider", "Rent takes most of it").Attr("aria-valuetext")
	if !strings.Contains(says, "$40.00") || !strings.Contains(says, "As now $70.00") {
		t.Errorf("it says %q", says)
	}
	if len(s.QueryAll(`path[data-other="true"]`)) != 1 {
		t.Error("the other way is not drawn")
	}
}
