// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/money"
)

// DayAmount is an amount on a day.
type DayAmount struct {
	Day    time.Time
	Amount money.Money
}

// DayAmounts are the days of a kernel area for a picture. Each area has a type of its own for them.
func DayAmounts[D ~struct {
	Day    time.Time
	Amount money.Money
}](days []D) []DayAmount {
	out := make([]DayAmount, len(days))
	for i, day := range days {
		out[i] = DayAmount(day)
	}
	return out
}

// TrendOpts parameterises Trend. All amounts are in one currency, and each list is in the order
// of its days.
type TrendOpts struct {
	// Title says what the line shows: "Up $640 since January".
	Title kit.Text
	// Name and OtherName name the two lines, when there are two.
	Name, OtherName kit.Text
	Past            rx.Getter[[]DayAmount]
	// Expected goes on where Past ends, dotted. Nil leaves it out.
	Expected rx.Getter[[]DayAmount]
	// Other is a second line to compare with. Nil leaves it out.
	Other rx.Getter[[]DayAmount]
	// Ink is the colour of the line: OwedInk for the balance of a debt. Zero is the usual green.
	Ink Ink
	// Say writes an amount for the mark, readout, table and axis when a sign would mislead.
	// On the axis it is used only for negative amounts.
	Say func(amount money.Money, full bool) string
	// Small is for a tile that leads to the numbers as a whole. Nothing in it can be pressed: it has no
	// line that reads out and no table, and a screen reader hears the last day with its amount.
	Small bool
}

// Trend draws an amount over time in a tile, a panel or a drawer. It is the LinePicture without a
// sheet of its own, with the last known day written on it. Until there are two days to compare it
// says so.
func Trend(ctx context.Context, o TrendOpts) h.Node {
	id := a11y.UseID(ctx, "trend")
	days := func(t *rx.Track) bool {
		n := len(o.Past(t))
		if o.Expected != nil {
			n += len(o.Expected(t))
		}
		return n > 1
	}
	return h.IfElse(days, func(ctx context.Context) h.Node {
		language := Tongue(ctx)
		line := LineOpts{Ink: o.Ink, Say: o.Say, Line: o.Past, Expected: o.Expected, Mark: func(t *rx.Track) *LineMark {
			language(t)
			return lastMarkWith(o.Past(t), o.Say)
		}}
		if o.Other != nil {
			line.Other, line.OtherName, line.Name = o.Other, o.OtherName, firstOf(o.Name, kit.Msg("web.trend.past"))
		}
		picture := LinePicture(line)
		picture.still, picture.bare = o.Small, o.Small
		return Showpiece(ctx, ShowpieceOpts{ID: id, Title: o.Title, Quiet: true, Picture: picture})
	}, func(ctx context.Context) h.Node {
		return h.P(noteStyle.Sheet(), kit.Msg("web.trend.tooFew").Node(ctx))
	})
}

// lastMark writes the last day of a line with its amount: "Dec 22, $143,279".
func lastMark(line []DayAmount) *LineMark { return lastMarkWith(line, nil) }

func lastMarkWith(line []DayAmount, say func(money.Money, bool) string) *LineMark {
	if len(line) == 0 {
		return nil
	}
	last := line[len(line)-1]
	amount := AmountText(last.Amount)
	if say != nil {
		amount = say(last.Amount, false)
	}
	return &LineMark{Day: last.Day, Text: DateText(last.Day, DayShort) + ", " + amount}
}

// goingOn starts what is expected at the last known point, so that the line has no hole.
func goingOn(past, expected []DayAmount) []DayAmount {
	if len(past) == 0 || len(expected) == 0 {
		return expected
	}
	return append([]DayAmount{past[len(past)-1]}, expected...)
}
