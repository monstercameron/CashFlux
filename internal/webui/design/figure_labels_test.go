// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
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

// standing is where an amount of the axis is written.
func standing(places rx.Getter[axisPlaces], value float64) (wide, small figureAt) {
	found := places(rx.Untracked())
	return figureAt(sideOf(found.wide, value)), figureAt(sideOf(found.small, value))
}

// Debts that end one after the other: the end and the first one have words, no other point lies under
// one of theirs, and the amounts of the axis stand under each other.
func TestAPictureHasTwoNotes(t *testing.T) {
	line := owedOver(60000, 55000, 50000, 45000, 40000, 35000, 30000, 26000, 22000, 18000, 14000, 10000, 8000, 6000, 5000, 4000, 3000, 2000, 1000, 500, 0)
	b := &bandsPicture{BandsOpts: BandsOpts{Line: rx.Const(line), Marks: rx.Const(marksAt(line, 20, 4, 9, 13, 19))}, words: context.Background()}
	b.line = linePicture{LineOpts: LineOpts{Line: b.days}}
	flags := b.flags(rx.Untracked())
	for i, f := range flags {
		want := f.mark.Day.Equal(line[20].Day) || f.mark.Day.Equal(line[4].Day)
		if f.wide.there != want {
			t.Errorf("%s has words: %t", f.mark.Text, f.wide.there)
		}
		if own := widePrint.words(f.mark.Text, f.x, f.y, f.wide.line); i > 0 && want && slices.ContainsFunc(b.strokes(rx.Untracked()), func(line []float64) bool { return widePrint.crosses(line, own) }) {
			t.Errorf("the line runs through %s", f.mark.Text)
		}
	}
	places, sides := b.figures(rx.Untracked()).wide, map[bool]bool{}
	for _, place := range places {
		sides[place.at == aboveEnd || place.at == underEnd] = true
	}
	if len(places) < 3 || len(sides) != 1 {
		t.Errorf("the amounts stand %+v", places)
	}
}

// A point without words that lies on another one is not drawn.
func TestNoPointLiesOnAnother(t *testing.T) {
	flags := []flag{{x: 0.990, y: 0.98}, {x: 1, y: 1, wide: berth{there: true}}, {x: 0.5, y: 0.5}, {x: 0.505, y: 0.5}}
	if got := uncovered(flags); len(got) != 2 || got[0].x != 1 || got[1].x != 0.5 {
		t.Errorf("%+v stay", got)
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
	// On a phone the line runs through the amount at the top, so all of them go to the other side.
	for name, c := range map[string]struct {
		opts        BandsOpts
		value       float64
		wide, small figureAt
	}{
		"nothing near":              {BandsOpts{Line: rx.Const(line)}, 10000, aboveRule, aboveEnd},
		"a line across a phone's":   {BandsOpts{Line: rx.Const(line)}, 20000, aboveRule, aboveEnd},
		"a mark far away":           {BandsOpts{Line: rx.Const(line), Marks: rx.Const(marksAt(line, 1))}, 10000, aboveRule, aboveEnd},
		"the edge of a band below":  {BandsOpts{Line: rx.Const(line), Bands: own(29000)}, 30000, aboveRule, aboveEnd},
		"a band at the rule itself": {BandsOpts{Line: rx.Const(line), Bands: own(30000)}, 30000, aboveRule, aboveEnd},
		"the edge of a band above":  {BandsOpts{Line: rx.Const(line), Bands: own(31000)}, 30000, underRule, underEnd},
	} {
		b := &bandsPicture{BandsOpts: c.opts, words: context.Background()}
		b.line = linePicture{LineOpts: LineOpts{Line: b.days}}
		if wide, small := standing(b.figures, c.value); wide != c.wide || small != c.small {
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
		b := &bandsPicture{BandsOpts: BandsOpts{Line: rx.Const(line), Today: rx.Const(c.today)}}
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

// The words of the marked point stand clear of the line, whatever way it comes and goes.
func TestTheMarkedPointHasItsWordsBesideTheLine(t *testing.T) {
	usd := func(dollars int64) rx.Getter[money.Money] { return rx.Const(money.New(dollars*100, "USD")) }
	for name, c := range map[string]struct {
		amounts []int64
		opts    LineOpts
	}{
		"cash that falls":      {[]int64{52000, 52000, 49000, 49000, 45641, 45641, 45641}, LineOpts{Start: usd(52000)}},
		"cash that comes back": {[]int64{52000, 50000, 45641, 45641, 51000, 51000, 51000}, LineOpts{Start: usd(52000)}},
		"low at the end":       {[]int64{52000, 51000, 50000, 49000, 48000, 47000, 45641}, LineOpts{}},
		"low at the start":     {[]int64{45641, 47000, 48000, 49000, 50000, 51000, 52000}, LineOpts{}},
		"high at the end":      {[]int64{45641, 47000, 48000, 49000, 50000, 51000, 52000}, LineOpts{Today: rx.Const(owedOver(1, 1, 1, 1, 1, 1, 1)[6].Day)}},
		"a dip":                {[]int64{52000, 50000, 48000, 45641, 48000, 50000, 52000}, LineOpts{}},
		"above what to keep":   {[]int64{3100, 3000, 3000, 2600, 700, 637, 637}, LineOpts{Start: usd(3100), Keep: usd(500)}},
	} {
		l := &linePicture{LineOpts: c.opts, words: context.Background()}
		line := owedOver(c.amounts...)
		low := 0
		for i, amount := range c.amounts {
			if amount < c.amounts[low] {
				low = i
			}
		}
		if c.opts.Today != nil {
			low = len(line) - 1
		}
		l.Line, l.Mark = rx.Const(line), rx.Const(&LineMark{Day: line[low].Day, Text: "Lowest: $45,641.38"})
		for window, p := range map[string]print{"wide": widePrint, "mid": midPrint, "small": smallPrint} {
			at, own := l.beside(rx.Untracked(), p)
			if at == nowhere {
				t.Errorf("%s, %s: the point has no words", name, window)
			}
			for _, stroke := range l.strokes(rx.Untracked()) {
				if ink, there := p.stroke(stroke, own.left/p.width, own.right/p.width); there && ink.meets(own) {
					t.Errorf("%s, %s: the line runs through the words %s the point", name, window, at)
				}
			}
			for _, value := range rules(l.scaleOf(rx.Untracked())) {
				wide, small := standing(l.figures, value)
				if p == widePrint && wide != leftOut && p.figure(l.money(value, rx.Untracked()), axisInset, l.scaleOf(rx.Untracked()).down(value), wide).meets(own) ||
					p == smallPrint && small != leftOut && p.figure(l.money(value, rx.Untracked()), axisInset, l.scaleOf(rx.Untracked()).down(value), small).meets(own) {
					t.Errorf("%s, %s: the amount %v lies under the words", name, window, value)
				}
			}
		}
	}
}

// A debt that is paid off fast runs steeply to its end. The words there stand above the line, and not on it.
func TestTheLastWordsStandAboveASteepEnd(t *testing.T) {
	for name, months := range map[string]int{"two years": 24, "five years": 60} {
		var owed []int64
		for i := range months + 1 {
			owed = append(owed, int64(10000*(months-i)/months))
		}
		line := owedOver(owed...)
		b := &bandsPicture{BandsOpts: BandsOpts{Line: rx.Const(line), Marks: rx.Const([]LineMark{{Day: line[months].Day, Text: "Done in April 2032"}})}, words: context.Background()}
		b.line = linePicture{LineOpts: LineOpts{Line: b.days}}
		f := b.flags(rx.Untracked())[0]
		own := widePrint.words(f.mark.Text, f.x, f.y, f.wide.line)
		if !f.wide.there || slices.ContainsFunc(b.strokes(rx.Untracked()), func(line []float64) bool { return widePrint.crosses(line, own) }) {
			t.Errorf("%s: the words lie on the line, %+v", name, f.wide)
		}
	}
}

// On Home the days before today fall and dip on the left of the point, and the panels beside the drawing
// make it higher. The words stand on the other side, and are left out where no side is clear.
func TestTheWordsHideNoDip(t *testing.T) {
	past := []int64{49900, 48400, 48100, 48050, 47650, 47200, 47200, 47150, 46950, 46900, 46850, 46850, 46850, 46800, 46250, 46200, 45650, 46650, 46500, 46250, 46250, 45911}
	for name, c := range map[string]struct {
		days int
		want side
	}{"nine days to come": {9, aboveRight}, "one day to come": {1, nowhere}} {
		all := owedOver(append(slices.Clone(past), slices.Repeat([]int64{45861}, c.days)...)...)
		line, text := all[len(past):], "Lowest: $45,861.38"
		l := &linePicture{words: context.Background(), LineOpts: LineOpts{Start: rx.Const(all[len(past)-1].Amount), Past: rx.Const(all[:len(past)]), Line: rx.Const(line),
			Mark: rx.Const(&LineMark{Day: line[0].Day, Text: text}), Drops: rx.Const([]LineDrop{{Day: line[0].Day, Name: "Gym", Amount: money.New(5000, "USD")}})}}
		at, _ := l.beside(rx.Untracked(), midPrint)
		if at != c.want {
			t.Errorf("%s: the words stand %s the point, not %s", name, at, c.want)
		}
		x, y, _ := l.spot(rx.Untracked(), dayID(line[0].Day))
		for _, p := range []print{midPrint, midPrint.tall()} {
			for _, stroke := range l.strokes(rx.Untracked()) {
				if at != nowhere && p.crosses(stroke, p.beside(text, x, y, at)) {
					t.Errorf("%s: a line runs through the words when the drawing is %v high", name, p.height)
				}
			}
		}
	}
}

// The table has every payment of a day, though the picture names only two.
func TestTheTableHasEveryPayment(t *testing.T) {
	line := owedOver(300, 200)
	var drops []LineDrop
	for _, name := range []string{"Rent", "Power", "Water", "Phone"} {
		drops = append(drops, LineDrop{Day: line[1].Day, Name: name, Amount: money.New(2500, "USD")})
	}
	l := &linePicture{LineOpts: LineOpts{Line: rx.Const(line), Drops: rx.Const(drops)}, words: context.Background()}
	part := l.parts(rx.Untracked())[1]
	if strings.Contains(part.Note, "Water") || part.whole != "Rent \u2212$25.00, Power \u2212$25.00, Water \u2212$25.00, Phone \u2212$25.00" {
		t.Errorf("the note is %q, the table has %q", part.Note, part.whole)
	}
	text := "Rent (late) \u2212$25.00, Power \u2212$96.00"
	var all string
	var whole []string
	for _, m := range morsels(text) {
		all += m.text
		if m.whole {
			whole = append(whole, m.text)
		}
	}
	if all != text || !slices.Equal(whole, []string{"\u2212$25.00,", "\u2212$96.00"}) {
		t.Errorf("%q was cut into %q, whole are %q", text, all, whole)
	}
}

// R7-7-6 / R6-L2: on a mid-width Debt drawing (768 and 1024 px, ~660x210), no mark label overlaps an axis amount.
func TestDebtBandsMidSizeAvoidsMarkAxisOverlap(t *testing.T) {
	// 68 months from Dec 2026 to Aug 2032, starting at $79,111 down to $0, with marks at Feb 2031 (month 50) and Aug 2032 (month 68).
	var owed []int64
	for i := range 69 {
		owed = append(owed, int64(79111*(68-i)/68))
	}
	line := owedOver(owed...)
	marks := []LineMark{
		{Day: line[50].Day, Text: "2 debts gone"},
		{Day: line[68].Day, Text: "Done in August 2032"},
	}
	b := &bandsPicture{BandsOpts: BandsOpts{Line: rx.Const(line), LineName: kit.Lit("All together"), Marks: rx.Const(marks)}, words: context.Background()}
	b.line = linePicture{LineOpts: LineOpts{Line: b.days}}
	flags := b.flags(rx.Untracked())
	figs := b.figures(rx.Untracked())
	s := b.scaleOf(rx.Untracked())
	// Check at actual 768/1024 px dimensions (675x240 and 660x210): mid placement must keep flags off axis amounts.
	for _, p := range []print{{width: 660, height: 210, letter: 7, line: 26, first: 34}, {width: 675, height: 240, letter: 7, line: 26, first: 34}} {
		flagBoxes := p.taken(flags, midBerth)
		for value, place := range figs.mid {
			if place.at == leftOut {
				continue
			}
			amtBox := p.figure(b.money(value, rx.Untracked()), axisInset, s.down(value), place.at)
			for _, fb := range flagBoxes {
				if amtBox.meets(fb) {
					t.Errorf("%gx%g: axis amount %s (%s: %+v) overlaps mark box %+v", p.width, p.height, b.money(value, rx.Untracked()), place.at, amtBox, fb)
				}
			}
		}
	}
}

// R6-L3: on a narrow Household drawing (1024 px side-by-side, ~316x192) where band tags are hidden,
// invisible tags must not block clear axis spots and force $5,000 onto a band edge.
func TestSmallBandsIgnoreHiddenTagsWhenPlacingAxisAmounts(t *testing.T) {
	// Household shape: Marcus got $4,700 from day 1, Priya got $1,144 then $2,288 on day 18; total uppr crosses $5,000 on left and sits near $7,000 on right.
	n := 27
	var line []DayAmount
	var marcusIn, priyaIn, marcusOut, priyaOut []money.Money
	for i := range n {
		pIn := int64(114400)
		if i >= 17 {
			pIn = 228800
		}
		mOut := int64(150000 + i*3000)
		pOut := int64(100000 + i*8500)
		marcusIn = append(marcusIn, money.New(470000, "USD"))
		priyaIn = append(priyaIn, money.New(pIn, "USD"))
		marcusOut = append(marcusOut, money.New(mOut, "USD"))
		priyaOut = append(priyaOut, money.New(pOut, "USD"))
		line = append(line, DayAmount{Day: time.Date(2026, time.December, 1+i, 0, 0, 0, 0, time.UTC), Amount: money.New(470000+pIn-mOut-pOut, "USD")})
	}
	b := &bandsPicture{BandsOpts: BandsOpts{
		Line: rx.Const(line), LineName: kit.Lit("Left"),
		Bands: rx.Const([]TimeBand{
			{ID: "in-m", Name: "Marcus Hartley got", Amounts: marcusIn},
			{ID: "in-p", Name: "Priya Hartley got", Amounts: priyaIn},
		}),
		Below: rx.Const([]TimeBand{
			{ID: "out-m", Name: "Marcus Hartley spent", Amounts: marcusOut},
			{ID: "out-p", Name: "Priya Hartley spent", Amounts: priyaOut},
		}),
	}, words: context.Background()}
	b.line = linePicture{LineOpts: LineOpts{Line: b.days}}
	figs := b.figures(rx.Untracked()).small
	place, ok := figs[5000]
	if !ok || place.at == leftOut {
		t.Fatalf("$5,000 missing from small axis places: %+v", figs)
	}
	s := b.scaleOf(rx.Untracked())
	own := smallPrint.figure("$5,000", axisInset, s.down(5000), place.at)
	for _, stroke := range b.strokes(rx.Untracked()) {
		if smallPrint.crosses(stroke, own) {
			t.Errorf("small $5,000 placed at %q (%+v) is crossed by a band edge", place.at, own)
		}
	}
}
