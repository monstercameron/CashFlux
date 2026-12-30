// SPDX-License-Identifier: MIT

package specimen

import (
	"context"
	"math"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func sidesPart(ctx context.Context, _ *router.Context) h.Node {
	longer, from, to := rx.New(false), rx.New(time.Time{}), rx.New(time.Time{})
	points := func(t *rx.Track) []design.SidesPoint {
		var out []design.SidesPoint
		grow := 1.0
		if longer.Get(t) {
			grow = 1.6
		}
		for i := range 25 {
			own := 168000 + grow*1900*float64(i) + 5200*math.Sin(float64(i)/2.2)
			owe := 92000 - 2300*float64(i)
			out = append(out, design.SidesPoint{Day: time.Date(2024, time.December+time.Month(i), 1, 0, 0, 0, 0, time.UTC), Up: dollarsOf(own), Down: dollarsOf(owe), Line: dollarsOf(own - owe)})
		}
		return out
	}
	return onPage(ctx, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return design.Showpiece(ctx, design.ShowpieceOpts{ID: "sides", Title: kit.Lit("You owe less every month, and own more"), Picture: design.SidesPicture(design.SidesOpts{
					Points: points, UpName: kit.Lit("What you own"), DownName: kit.Lit("What you owe"), LineName: kit.Lit("Net worth"),
					Marks: func(t *rx.Track) []design.LineMark {
						p := points(t)
						return []design.LineMark{{Day: p[24].Day, Text: "Dec 1: " + design.AmountText(p[24].Line)}, {Day: p[9].Day, Text: "Car paid off"}}
					},
					Stretch: &design.Stretch{From: from.Get, To: to.Get, Choose: func(a, b time.Time) { from.Set(a); to.Set(b) }},
				})})
			},
			func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "change"}, Label: kit.Lit("Other figures"), Variant: kit.Secondary, OnClick: func() { longer.Set(!longer.Peek()) }})
			},
		}})
	})
}

func bandsPart(ctx context.Context, _ *router.Context) h.Node {
	more := rx.New(2.0)
	const each = 50.0
	type debt struct {
		id, name   string
		owed, pays float64
	}
	debts := []debt{{"house", "Student loan", 9800, 190}, {"car", "Car", 7400, 240}, {"visa", "Visa", 3100, 120}, {"store", "Store card", 640, 40}}
	// melt pays every debt each month, and gives what is left over to the smallest one.
	melt := func(t *rx.Track) (line []design.DayAmount, bands []design.TimeBand, ends []design.LineMark) {
		left := make([]float64, len(debts))
		bands = make([]design.TimeBand, len(debts))
		for i, d := range debts {
			left[i], bands[i] = d.owed, design.TimeBand{ID: d.id, Name: d.name}
		}
		for m := range 61 {
			day, sum, extra := time.Date(2026, time.December+time.Month(m), 1, 0, 0, 0, 0, time.UTC), 0.0, each*more.Get(t)
			for i := len(debts) - 1; i >= 0; i-- {
				if m > 0 && left[i] > 0 {
					pay := min(debts[i].pays+extra, left[i])
					extra += debts[i].pays - pay
					if left[i] -= pay; left[i] == 0 {
						ends = append(ends, design.LineMark{Day: day, Text: debts[i].name + " " + day.Format("Jan 2006")})
					}
				} else if m > 0 {
					extra += debts[i].pays
				}
				bands[i].Amounts = append(bands[i].Amounts, dollarsOf(left[i]))
				sum += left[i]
			}
			line = append(line, design.DayAmount{Day: day, Amount: dollarsOf(sum)})
		}
		return line, bands, ends
	}
	return onPage(ctx, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{ID: "bands", Title: kit.Fn(func(t *rx.Track) string {
			_, _, ends := melt(t)
			return "The last debt is gone in " + ends[len(ends)-1].Day.Format("January 2006")
		}), Longest: rx.Const("The last debt is gone in September 2029"),
			Control: func(ctx context.Context) h.Node {
				return design.WhatIf(ctx, design.WhatIfOpts{ID: "more", Label: kit.Lit("More each month"), Value: more, Stops: 9, Format: func(_ *rx.Track, stop int) string { return design.AmountText(dollarsOf(each * float64(stop))) },
					Says: func(t *rx.Track) []design.Sentence {
						_, _, ends := melt(t)
						return []design.Sentence{design.Written(design.Word("a", "Free of debt in "+ends[len(ends)-1].Day.Format("January 2006")+"."))}
					}})
			},
			Picture: design.BandsPicture(design.BandsOpts{
				Line:  func(t *rx.Track) []design.DayAmount { line, _, _ := melt(t); return line },
				Bands: func(t *rx.Track) []design.TimeBand { _, bands, _ := melt(t); return bands },
				Marks: func(t *rx.Track) []design.LineMark { _, _, ends := melt(t); return ends }, Today: rx.Const(december),
			})})
	})
}

func figurePart(ctx context.Context, _ *router.Context) h.Node {
	total := func(dollars float64) *kernel.Total { return &kernel.Total{Amount: dollarsOf(dollars)} }
	return onPage(ctx, func(ctx context.Context) h.Node {
		return design.Beside(ctx, func(ctx context.Context) h.Node {
			return design.KeyFigure(ctx, design.KeyFigureOpts{Title: kit.Lit("You can spend"), Figure: rx.Const(kernel.Total{Amount: money.New(141260, "USD")}),
				Note: rx.Const([]design.Sentence{design.Written(design.Word("a", "Two balances have not been confirmed since November."))}),
				Rows: rx.Const([]design.Row{
					{ID: "cash", Title: "In your accounts", Href: "/accounts", Total: total(4312.6)}, {ID: "late", Title: "Late payments", Href: "/bills", Total: total(-620)},
					{ID: "bills", Title: "Bills until Friday, December 25", Href: "/bills", Total: total(-1980)}, {ID: "goals", Title: "Set aside for goals", Detail: "Trip to the lake, A new roof", Href: "/goals", Total: total(-300)},
				}), Sum: kit.Lit("Left to spend")})
		}, func(context.Context) h.Node { return h.Fragment() })
	})
}

func pathPart(ctx context.Context, _ *router.Context) h.Node {
	names := []string{"Make a budget", "Keep $1,000 for surprises", "Take the whole employer match", "Pay off expensive debt", "Three months of spending in reserve", "Use the tax room", "Pay off the rest", "Invest for later", "Teach the children"}
	here := rx.New(3)
	stops := func(t *rx.Track) []design.PathStop {
		var out []design.PathStop
		for i, name := range names {
			state := design.StopOpen
			switch {
			case i < here.Get(t) || i == 6:
				state = design.StopDone
			case i == 5:
				state = design.StopUnclear
			}
			out = append(out, design.PathStop{ID: name, Name: name, State: state})
		}
		return out
	}
	return onPage(ctx, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return design.Showpiece(ctx, design.ShowpieceOpts{ID: "path", Title: kit.Lit("Expensive debt comes before the reserve"), Choose: func(string) {}, ChooseLabel: kit.Lit("Open this step"),
					Picture: design.PathPicture(stops, func(t *rx.Track) string { return names[here.Get(t)] })})
			},
			func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "change"}, Label: kit.Lit("This step is done"), Variant: kit.Secondary, OnClick: func() { here.Set((here.Peek() + 1) % 5) }})
			},
		}})
	})
}
