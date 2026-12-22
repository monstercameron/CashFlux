// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/money"
)

func owedOver(owed ...int64) []DayAmount {
	var out []DayAmount
	for i, dollars := range owed {
		out = append(out, DayAmount{Day: time.Date(2026, time.Month(12+i), 1, 0, 0, 0, 0, time.UTC), Amount: money.New(dollars*100, "USD")})
	}
	return out
}

func marksAt(line []DayAmount, months ...int) []LineMark {
	var out []LineMark
	for _, m := range months {
		out = append(out, LineMark{Day: line[m].Day, Text: "Store card " + line[m].Day.Format("Jan 2006")})
	}
	return out
}

func TestWordsOnADrawingNeverOverlap(t *testing.T) {
	line := owedOver(24000, 22000, 20000, 18000, 16000, 14000, 12000, 10000, 8000, 6000, 4000, 2000, 0, 0, 0)
	for name, months := range map[string][]int{"alone": {5}, "side by side": {4, 5, 6}, "at both ends": {0, 1, 11, 12}, "all": {0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}} {
		t.Run(name, func(t *testing.T) {
			b := &bandsPicture{BandsOpts: BandsOpts{Line: rx.Const(line), LineName: kit.Lit("You owe"), Marks: rx.Const(marksAt(line, months...))}, words: context.Background()}
			b.line = linePicture{LineOpts: LineOpts{Line: b.days}}
			flags := b.flags(rx.Untracked())
			for window, p := range map[string]struct {
				print
				pick func(flag) berth
			}{"wide": {widePrint, wideBerth}, "small": {smallPrint, smallBerth}} {
				words := p.taken(flags, p.pick)
				if x, y, found := b.named(rx.Untracked()); found {
					own := p.words("You owe", 0.5, y, 0)
					own.left, own.right = own.left+(x-0.5)*p.width, own.right+(x-0.5)*p.width
					words = append(words, own)
				}
				for i, one := range words {
					if one.left < 0 || one.right > p.width || one.top < 0 {
						t.Errorf("%s: words leave the drawing: %+v", window, one)
					}
					for _, other := range words[:i] {
						if one.meets(other) {
							t.Errorf("%s: %+v lies on %+v", window, one, other)
						}
					}
				}
				if last := p.pick(flags[len(flags)-1]); !last.there {
					t.Errorf("%s: the last mark has no words", window)
				}
			}
		})
	}
}

func TestTheAxisGivesWayToWordsAndLines(t *testing.T) {
	line := owedOver(24000, 18000, 10000, 5000, 0)
	own := func(dollars int64) rx.Getter[[]TimeBand] {
		band := TimeBand{ID: "own", Name: "You own"}
		for range line {
			band.Amounts = append(band.Amounts, money.New(dollars*100, "USD"))
		}
		return rx.Const([]TimeBand{band})
	}
	for name, c := range map[string]struct {
		opts        BandsOpts
		value       float64
		wide, small figureAt
	}{
		"nothing near":              {BandsOpts{Line: rx.Const(line)}, 10000, underRule, underRule},
		"a line across a phone's":   {BandsOpts{Line: rx.Const(line)}, 20000, underRule, leftOut},
		"a mark far away":           {BandsOpts{Line: rx.Const(line), Marks: rx.Const(marksAt(line, 1))}, 5000, underRule, underRule},
		"the edge of a band below":  {BandsOpts{Line: rx.Const(line), Bands: own(29000)}, 30000, aboveRule, aboveRule},
		"a band at the rule itself": {BandsOpts{Line: rx.Const(line), Bands: own(30000)}, 30000, underRule, underRule},
	} {
		b := &bandsPicture{BandsOpts: c.opts, words: context.Background()}
		b.line = linePicture{LineOpts: LineOpts{Line: b.days}}
		if wide, small := b.figure(c.value, rx.Untracked()); wide != c.wide || small != c.small {
			t.Errorf("%s: the amount stands %q and %q, not %q and %q", name, wide, small, c.wide, c.small)
		}
	}
}

func TestALineAloneFillsItsPaper(t *testing.T) {
	line := owedOver(126084, 131000, 137500, 142116)
	b := &bandsPicture{BandsOpts: BandsOpts{Line: rx.Const(line), Bands: rx.Const([]TimeBand(nil))}, words: context.Background()}
	b.line = linePicture{LineOpts: LineOpts{Line: b.days}}
	points := b.outline(rx.Untracked())
	if from, to := points[1], points[len(points)-1]; from < 0.8 || to > 0.2 {
		t.Errorf("the line goes from %.2f to %.2f of the height", from, to)
	}
	b.Bands = rx.Const([]TimeBand{{ID: "own", Amounts: []money.Money{line[0].Amount, line[1].Amount, line[2].Amount, line[3].Amount}}})
	if s := b.scaleOf(rx.Untracked()); s.low != 0 {
		t.Errorf("under bands the paper begins at %.0f", s.low)
	}
}

func TestBandsRestOnTodayAndEndAfterTheLastDebt(t *testing.T) {
	line := owedOver(300, 200, 100, 0, 0, 0, 0, 0)
	for _, c := range []struct {
		name  string
		today time.Time
		want  string
	}{
		{"today", line[1].Day.AddDate(0, 0, 9), "20270101"},
		{"before the first day", line[0].Day.AddDate(0, -1, 0), "20261201"},
		{"long after", line[7].Day, "20270301"},
		{"no day given", time.Time{}, "20270301"},
	} {
		b := &bandsPicture{BandsOpts: BandsOpts{Line: rx.Const(line), Today: c.today}}
		if got := b.resting(rx.Untracked()); got != c.want {
			t.Errorf("%s: it rests on %s, not %s", c.name, got, c.want)
		}
		if got := len(b.days(rx.Untracked())); got != 4 {
			t.Errorf("%s: %d days are drawn, not 4", c.name, got)
		}
	}
}

func TestAMarkThatWritesTheAmountIsNotReadTwice(t *testing.T) {
	line := owedOver(300, 200)
	b := &bandsPicture{BandsOpts: BandsOpts{Line: rx.Const(line), Marks: rx.Const([]LineMark{{Day: line[0].Day, Text: "Car paid off"}, {Day: line[1].Day, Text: "Today, $200"}})}}
	b.line = linePicture{LineOpts: LineOpts{Line: b.days}}
	parts := b.parts(rx.Untracked())
	if parts[0].Note != "Car paid off" || parts[1].Note != "" {
		t.Errorf("the notes are %q and %q", parts[0].Note, parts[1].Note)
	}
}

func TestMonthsOverTwoYearsAreToldApart(t *testing.T) {
	first := time.Date(2025, time.March, 14, 0, 0, 0, 0, time.UTC)
	for months := 1; months < 60; months++ {
		seen, last := map[string]bool{}, first.AddDate(0, months, 0)
		for _, d := range calendar(first, last, func(d time.Time) float64 { return d.Sub(first).Hours() / last.Sub(first).Hours() }) {
			if key := dayID(d.day) + d.text; seen[key] {
				t.Errorf("%d months: %s stands there twice", months, d.text)
			} else {
				seen[key] = true
			}
		}
	}
	var said []string
	last := first.AddDate(0, 18, 0)
	for _, d := range calendar(first, last, func(d time.Time) float64 { return d.Sub(first).Hours() / last.Sub(first).Hours() }) {
		said = append(said, d.text)
	}
	if got := strings.Join(said, ", "); got != "Jul 2025, Nov, Mar 2026, Jul" {
		t.Errorf("18 months are written as %s", got)
	}
}
