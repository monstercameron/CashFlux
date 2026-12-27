// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The names of two lines stand clear of both lines, of each other and of the amounts of the axis.
func TestTheNamesOfTwoLinesStandClear(t *testing.T) {
	usd := func(dollars int64) rx.Getter[money.Money] { return rx.Const(money.New(dollars*100, "USD")) }
	for name, c := range map[string]struct {
		line, other []int64
		start       rx.Getter[money.Money]
	}{
		"a purchase in steps":       {[]int64{9000, 9000, 6000, 6000, 5500, 5500, 8000, 8000, 7600, 7600}, []int64{9000, 9000, 9000, 9000, 8500, 8500, 11000, 11000, 10600, 10600}, usd(9000)},
		"two ways that part slowly": {[]int64{100, 180, 290, 430, 610, 840, 1130, 1500, 1970, 2560}, []int64{100, 160, 230, 310, 400, 500, 610, 730, 860, 1000}, nil},
		"three days that climb":     {[]int64{23, 652, 652}, []int64{600, 600, 600}, nil},
		"three days that fall":      {[]int64{652, 23, 23}, []int64{600, 600, 600}, nil},
		"two ways that fall":        {[]int64{2560, 1970, 1500, 1130, 840, 610, 430, 290, 180, 100}, []int64{2560, 2300, 2050, 1800, 1550, 1300, 1050, 800, 550, 300}, nil},
	} {
		l := &linePicture{LineOpts: LineOpts{Line: rx.Const(owedOver(c.line...)), Other: rx.Const(owedOver(c.other...)), Start: c.start}, words: context.Background()}
		places := l.nameThem(rx.Untracked(), "If you buy it", "If you do not")
		for window, p := range map[string]print{"wide": widePrint, "small": smallPrint} {
			own, other := p.named("If you buy it", places.line), p.named("If you do not", places.other)
			if own.meets(other) {
				t.Errorf("%s, %s: the names lie on each other", name, window)
			}
			for _, words := range []box{own, other} {
				if words.left < 0 || words.right > p.width || words.top < 0 || words.bottom > p.height {
					t.Errorf("%s, %s: a name leaves the drawing: %+v", name, window, words)
				}
				for _, line := range l.strokes(rx.Untracked()) {
					if p.crosses(line, words) {
						t.Errorf("%s, %s: a line runs through a name at %+v", name, window, words)
					}
				}
			}
		}
	}
}

// A long name in a drawer has no free place on two lines that run close together. It still stands on the
// drawing with all its words.
func TestALongNameStaysOnTheDrawing(t *testing.T) {
	const plan = "What it takes to be in time"
	for name, amounts := range map[string][2][]int64{
		"climbing": {{0, 300, 700, 900, 1400, 1800, 2100, 2600}, {0, 400, 800, 1200, 1600, 2000, 2400, 2800}},
		"falling":  {{2600, 2100, 1800, 1400, 900, 700, 300, 0}, {2800, 2400, 2000, 1600, 1200, 800, 400, 0}},
	} {
		l := &linePicture{LineOpts: LineOpts{Line: rx.Const(owedOver(amounts[0]...)), Other: rx.Const(owedOver(amounts[1]...))}, words: context.Background()}
		places := l.nameThem(rx.Untracked(), "What you have", plan)
		for _, p := range []print{widePrint, midPrint, smallPrint} {
			for text, at := range map[string]namePlace{"What you have": places.line, plan: places.other} {
				if own := p.named(text, at); own.left < 0 || own.right > p.width || own.top < 0 || own.bottom > p.height {
					t.Errorf("%s, %v wide: %q leaves the drawing: %+v", name, p.width, text, own)
				}
			}
		}
	}
}

// Ninety days of cash with its bills leave little room on a phone. The amounts of the axis make way for
// the names then.
func TestTheAmountsMakeWayForTheNames(t *testing.T) {
	var line, usual []DayAmount
	cash := int64(4586138)
	for i := range 90 {
		day := time.Date(2026, time.December, 23+i, 0, 0, 0, 0, time.UTC)
		cash += map[int]int64{1: 200000, 6: -46000, 15: -62000, 17: -48000, 22: -150000}[day.Day()]
		line = append(line, DayAmount{Day: day, Amount: money.New(cash, "USD")})
		usual = append(usual, DayAmount{Day: day, Amount: money.New(cash-int64(i)*10200, "USD")})
	}
	l := &linePicture{LineOpts: LineOpts{
		Line: rx.Const(line), Other: rx.Const(usual), Name: kit.Lit("Before it"), OtherName: kit.Lit("With everyday spending"), Start: rx.Const(line[0].Amount), Whole: true,
		Mark: rx.Const(&LineMark{Day: line[0].Day, Text: "Lowest: $45,861 today"}),
	}, words: context.Background()}
	places, amounts := l.naming(rx.Untracked()), l.figures(rx.Untracked())
	for window, c := range map[string]struct {
		print
		amounts map[float64]amountPlace
	}{"wide": {widePrint, amounts.wide}, "small": {smallPrint, amounts.small}} {
		said := 0
		for value, amount := range c.amounts {
			if amount.at == leftOut {
				continue
			}
			said++
			for text, at := range map[string]namePlace{"Before it": places.line, "With everyday spending": places.other} {
				if amount.own.meets(c.named(text, at)) {
					t.Errorf("%s: %.0f lies on %q", window, value, text)
				}
			}
		}
		if said == 0 {
			t.Errorf("%s: the axis says no amount", window)
		}
	}
}

// A way that is all expected has a name in the middle too, and not at its one known point.
func TestAnExpectedLineIsNamedWhereTheLinesHaveParted(t *testing.T) {
	line := owedOver(24, 60, 110, 170, 240, 320, 420, 540, 300, 0)
	l := &linePicture{LineOpts: LineOpts{Line: rx.Const(line[:1]), Expected: rx.Const(line[1:]), Other: rx.Const(owedOver(24, 50, 90, 130, 170, 215, 260, 309, 0))}, words: context.Background()}
	if at := l.nameThem(rx.Untracked(), "At 7%", "At 4%").line; at.x < 0.2 {
		t.Errorf("the name stands at %.2f", at.x)
	}
}

// Cash that falls today falls through the place where the amounts of the axis begin.
func TestAnUprightLineDoesNotCutTheAmounts(t *testing.T) {
	fall := make([]int64, 60)
	for i := range fall {
		fall[i] = -14000
	}
	l := &linePicture{LineOpts: LineOpts{Line: rx.Const(owedOver(fall...)), Start: rx.Const(money.New(4564100, "USD"))}, words: context.Background()}
	for _, value := range rules(l.scaleOf(rx.Untracked())) {
		if value < 0 || value > 45000 {
			continue
		}
		if wide, _ := standing(l.figures, value); wide != aboveEnd && wide != underEnd {
			t.Errorf("%.0f stands %q", value, wide)
		}
	}
}

// Without the lowest and the highest amount of its axis a picture does not say how much it shows.
func TestTheOuterAmountsOfTheAxisStay(t *testing.T) {
	l := &linePicture{LineOpts: LineOpts{Line: rx.Const(owedOver(48000, 45700, 48300, 45700, 48300, 45700, 48300, 45700, 48300, 45700, 48300))}, words: context.Background()}
	s := l.scaleOf(rx.Untracked())
	var said []float64
	for _, value := range rules(s) {
		if !atFoot(s, value) {
			said = append(said, value)
		}
	}
	if len(said) < 2 {
		t.Fatalf("only %v have a rule", said)
	}
	for _, value := range []float64{said[0], said[len(said)-1]} {
		if wide, small := standing(l.figures, value); wide == leftOut || small == leftOut {
			t.Errorf("%.0f stands %q and %q", value, wide, small)
		}
	}
}

func TestADayWithBillsReadsTheOtherLineToo(t *testing.T) {
	line := owedOver(300, 200)
	l := &linePicture{LineOpts: LineOpts{
		Line: rx.Const(line), Other: rx.Const(owedOver(290, 150)), OtherName: kit.Lit("With your usual spending"), Whole: true,
		Drops: rx.Const([]LineDrop{{Day: line[1].Day, Name: "Rent", Amount: money.New(10000, "USD")}}),
	}, words: context.Background()}
	part := l.parts(rx.Untracked())[1]
	if part.Value != "$200" || part.Note != "With your usual spending $150, Rent \u2212$100" {
		t.Errorf("the day reads %q, %q", part.Value, part.Note)
	}
}

func TestAnEstimateHasNoCents(t *testing.T) {
	o := KeyFigureOpts{Whole: true, Rows: rx.Const([]Row{{ID: "a", Total: &kernel.Total{Amount: money.New(171500000, "USD")}, Signed: true}, {ID: "b", Total: &kernel.Total{Amount: money.New(-5000, "USD")}}, {ID: "c", Reading: "7%"}})}
	var said []string
	for _, row := range o.rows(rx.Untracked()) {
		said = append(said, row.Reading)
	}
	if got := strings.Join(said, " "); got != "+$1,715,000 \u2212\u2060$50 7%" {
		t.Errorf("the rows say %s", got)
	}
}

// A page that compares only now and then gives an empty Other. A line in steps starts from an amount, so
// it would be a level line there.
func TestALineThatIsNotThereIsNotDrawn(t *testing.T) {
	l := &linePicture{LineOpts: LineOpts{Line: rx.Const(owedOver(300, 200)), Other: rx.Const([]DayAmount(nil)), Start: rx.Const(money.New(30000, "USD"))}, words: context.Background()}
	if d := path(l.otherWay(rx.Untracked()), false); d != "" {
		t.Errorf("the other line is %q", d)
	}
	if d := path(l.outline(rx.Untracked(), nil, true), false); d == "" {
		t.Error("the line itself needs no days to show where the money stands")
	}
}
