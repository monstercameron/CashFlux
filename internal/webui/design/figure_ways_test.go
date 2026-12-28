// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func onMonth(year int, month time.Month) time.Time {
	return time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
}

// ways draws ways on a day halfway between January and December 2026.
func ways(t *testing.T, choose func(string), get rx.Getter[[]design.Way]) *webuitest.Screen {
	return showpiece(t, design.ShowpieceOpts{Picture: design.WaysPicture(design.WaysOpts{Today: rx.Const(onMonth(2026, time.July)), Ways: get}), Choose: choose})
}

// share reads a share out of the style of a part of a way.
func share(t *testing.T, s *webuitest.Screen, selector, name string) float64 {
	t.Helper()
	text, _ := s.QueryAll(selector)[0].CSSVar(name)
	value, err := strconv.ParseFloat(strings.TrimSuffix(text, "%"), 64)
	if err != nil {
		t.Fatalf("%s has %s: %q", selector, name, text)
	}
	return value
}

func TestInkInEqualStepsReachesToday(t *testing.T) {
	from, to, today := onMonth(2026, time.January), onMonth(2027, time.January), onMonth(2026, time.July)
	steps := int(math.Round(today.Sub(from).Hours() / to.Sub(from).Hours() * 100))
	way := func(id string, percent int) design.Way {
		return design.Way{ID: id, Name: id, From: from, Day: to, End: to, Percent: percent}
	}
	s := ways(t, nil, rx.Const([]design.Way{way("even", steps), way("behind", steps-20), way("ahead", steps+20)}))
	line := share(t, s, `[data-way="even"] [data-lane]`, "--today")
	ink := func(id string) float64 { return share(t, s, `[data-way="`+id+`"] [data-part="ink"]`, "--stop") }
	if got := ink("even"); math.Abs(got-line) > 1 {
		t.Errorf("equal steps reach %.1f%%, and today is at %.1f%%", got, line)
	}
	if ink("behind") >= line || ink("ahead") <= line {
		t.Errorf("behind reaches %.1f%%, ahead %.1f%%, and today is at %.1f%%", ink("behind"), ink("ahead"), line)
	}
}

// TestAnUnknownBeginningClaimsNothing checks that such a way starts at today's line, not before it.
func TestAnUnknownBeginningClaimsNothing(t *testing.T) {
	s := ways(t, nil, rx.Const([]design.Way{
		{ID: "old", Name: "Old", From: onMonth(2026, time.January), Day: onMonth(2027, time.January)}, {ID: "loan", Name: "Loan", Day: onMonth(2027, time.January), Percent: 50},
	}))
	line := share(t, s, `[data-way="loan"] [data-lane]`, "--today")
	if from := share(t, s, `[data-way="loan"] [data-part="road"]`, "--start"); from != line || from == 0 {
		t.Errorf("the way starts at %.1f%%, and today is at %.1f%%", from, line)
	}
}

func TestAWayWithoutADayIsInkedAsFarAsItIs(t *testing.T) {
	s := ways(t, nil, rx.Const([]design.Way{
		{ID: "bikes", Name: "Bikes", From: onMonth(2026, time.May), Waits: true}, {ID: "boat", Name: "Boat", From: onMonth(2026, time.May), End: onMonth(2027, time.May), Percent: 50},
	}))
	part := func(id, name, end string) float64 {
		return share(t, s, `[data-way="`+id+`"] [data-part="`+name+`"]`, end)
	}
	if start, stop := part("bikes", "ink", "--start"), part("bikes", "ink", "--stop"); start != stop {
		t.Errorf("nothing saved is inked from %.1f%% to %.1f%%", start, stop)
	}
	if got, want := part("boat", "ink", "--stop"), (part("boat", "road", "--start")+part("boat", "road", "--stop"))/2; math.Abs(got-want) > 0.1 {
		t.Errorf("half of the way is inked to %.1f%% instead of %.1f%%", got, want)
	}
}

func TestTryingMovesOnlyTheEnd(t *testing.T) {
	end := rx.New(onMonth(2027, time.March))
	s := ways(t, nil, func(t *rx.Track) []design.Way {
		return []design.Way{
			{ID: "trip", Name: "Trip", From: onMonth(2026, time.January), Day: onMonth(2027, time.January), Tried: true, Was: onMonth(2027, time.March), End: end.Get(t), EndText: end.Get(t).Format("Jan 2006"), Ends: "Reached in " + end.Get(t).Format("January 2006")},
			{ID: "roof", Name: "Roof", From: onMonth(2026, time.January), Day: onMonth(2027, time.June), End: onMonth(2027, time.May)},
		}
	})
	const late = `[data-way="trip"] [data-part="late"]`
	flag := share(t, s, late, "--start")
	if share(t, s, late, "--stop") <= flag {
		t.Error("an end after the day has no stretch behind the flag")
	}
	end.Set(onMonth(2040, time.March))
	s.Flush()
	if got := share(t, s, late, "--start"); got != flag {
		t.Errorf("trying a late end moved the flag from %.2f%% to %.2f%%", flag, got)
	}
	if text := s.Text(); !strings.Contains(text, "Mar 2040 \u2192") || !strings.Contains(text, "Reached in March 2040") {
		t.Errorf("an end beyond the paper is not told: %q", text)
	}
	end.Set(onMonth(2026, time.December))
	s.Flush()
	if share(t, s, late, "--start") != share(t, s, late, "--stop") {
		t.Error("an end before the day still has a stretch behind the flag")
	}
}

func TestOneFarDayDoesNotSqueezeTheOthers(t *testing.T) {
	from := onMonth(2026, time.January)
	s := ways(t, nil, rx.Const([]design.Way{
		{ID: "trip", Name: "Trip", From: from, Day: onMonth(2027, time.January)}, {ID: "car", Name: "Car", From: from, Day: onMonth(2027, time.June)},
		{ID: "home", Name: "Home", From: from, End: onMonth(2041, time.January), EndText: "Jan 2041"},
	}))
	if got := share(t, s, `[data-way="car"] [data-part="road"]`, "--stop"); got < 70 {
		t.Errorf("June 2027 stands at %.0f%% of the paper", got)
	}
}

// On a phone of 360 pixels the drawing is 232 wide in letters twice as large, and a year 61.
func TestNoYearIsCutInLargeLetters(t *testing.T) {
	const half = 100 * 61.0 / 232 / 2
	for months := 24; months <= 120; months += 3 {
		end := onMonth(2026, time.July).AddDate(0, months, 0)
		s := ways(t, nil, rx.Const([]design.Way{{ID: "trip", Name: "Trip", From: onMonth(2026, time.January), Day: end, End: end}}))
		stay := s.QueryAll(`[data-slim="true"]`)
		if len(stay) == 0 {
			t.Errorf("no year stays over %d months", months)
		}
		for _, year := range stay {
			place, _ := year.CSSVar("--at")
			if at, err := strconv.ParseFloat(strings.TrimSuffix(place, "%"), 64); err != nil || at < half || at > 100-half {
				t.Errorf("over %d months %s stands at %s, where the edge cuts it", months, year.Text(), place)
			}
		}
	}
}

// Two years with room for both stay in large letters: one alone does not say how long a year is.
func TestTwoYearsStayInLargeLetters(t *testing.T) {
	s := ways(t, nil, rx.Const([]design.Way{{ID: "home", Name: "Home", From: onMonth(2023, time.August), Day: onMonth(2029, time.November), End: onMonth(2033, time.May)}}))
	if stay := s.QueryAll(`[data-slim="true"]`); len(stay) != 2 {
		t.Errorf("%d years stay over ten years, want 2", len(stay))
	}
}

// Letters twice as large, on a phone, have room for less.
func TestWaysInLargeLetters(t *testing.T) {
	from := onMonth(2026, time.January)
	s := ways(t, nil, rx.Const([]design.Way{
		{ID: "trip", Name: "Trip", From: from, Day: onMonth(2029, time.June), End: onMonth(2028, time.June), EndText: "Jun 2028"},
		{ID: "car", Name: "Car", From: from, Day: onMonth(2027, time.June), End: onMonth(2028, time.September), EndText: "Sep 2028"},
	}))
	years := len(s.QueryAll("[data-slim]"))
	if slim := len(s.QueryAll(`[data-slim="true"]`)); slim == 0 || slim >= years {
		t.Errorf("%d of %d years stay in large letters", slim, years)
	}
	side := func(name string) string {
		out, _ := s.QueryAll(`[data-way="car"] [data-slim-side]`)[0].Attr(name)
		return out
	}
	if normal, slim := side("data-side"), side("data-slim-side"); normal != "after" || slim != "before" {
		t.Errorf("the month stands %s its knob, and %s it in large letters", normal, slim)
	}
}

func TestAWayCanBeChosen(t *testing.T) {
	chosen := rx.New("")
	s := ways(t, chosen.Set, func(t *rx.Track) []design.Way {
		return []design.Way{{ID: "trip", Name: "Trip", Note: "$10 of $20", Says: "$5 short", Chosen: chosen.Get(t) == "trip"}}
	})
	button := s.QueryAll(`[data-way="trip"] button`)[0]
	s.User.Click(button)
	s.Flush()
	if current, _ := s.QueryAll(`[data-way="trip"] button`)[0].Attr("aria-current"); chosen.Peek() != "trip" || current != "true" {
		t.Errorf("chose %q, marked %q", chosen.Peek(), current)
	}
	for _, want := range []string{"Trip", "$10 of $20", "$5 short"} {
		if !strings.Contains(button.Text(), want) {
			t.Errorf("the button does not say %q", want)
		}
	}
}
