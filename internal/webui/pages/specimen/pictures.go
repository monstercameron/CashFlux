// SPDX-License-Identifier: MIT

package specimen

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// pictureParts are the showpieces and what moves.
func pictureParts() []part {
	return []part{
		{"cash", "A line of cash with its bills", cashPart},
		{"compare", "Two lines and a what if", comparePart},
		{"reasons", "How one amount became another", reasonsPart},
		{"pace", "Bars that fill up to a limit", pacePart},
		{"sides", "What is owned and owed, with a stretch to choose", sidesPart},
		{"bands", "Debts that melt away one after the other", bandsPart},
		{"path", "A plan with its steps", pathPart},
		{"held", "What is owned and owed as two bars", heldPart},
		{"shares", "Counted things as one bar", sharesPart},
		{"choices", "Choices, folds and a legend, as on every page", choicesPart},
		{"dock", "A long page with its sum and its button in sight", dockPart},
		{"message", "A message with Undo while a drawer and a question are open", messagePart},
		{"swipe", "A question that one swipe answers", swipePart},
		{"figure", "A key figure with how it adds up", figurePart},
		{"nothing", "A showpiece without records", nothingPart},
		{"moves", "A stamp, a sheet with a back, rows that glide and a pencil mark", movesPart},
	}
}

func dollarsOf(dollars float64) money.Money { return money.New(int64(dollars*100), "USD") }

var december = time.Date(2026, time.December, 22, 0, 0, 0, 0, time.UTC)

func cashPart(ctx context.Context, _ *router.Context) h.Node {
	bills := map[int]design.LineDrop{
		1: {Name: "Electricity", Amount: dollarsOf(142.3)}, 3: {Name: "Car payment", Amount: dollarsOf(412)}, 6: {Name: "Rent", Amount: dollarsOf(1850)}, 8: {Name: "Paycheck", Amount: dollarsOf(2400), Comes: true}, 9: {Name: "Internet", Amount: dollarsOf(79)},
	}
	more := rx.New(false)
	line := func(t *rx.Track) (days []design.DayAmount, drops []design.LineDrop) {
		left := 3120.5
		if more.Get(t) {
			left = 2300
		}
		for i := range 11 {
			day := december.AddDate(0, 0, i)
			if bill, due := bills[i]; due {
				bill.Day = day
				if bill.Comes {
					left += 2 * design.PlotValue(bill.Amount)
				}
				left -= design.PlotValue(bill.Amount)
				drops = append(drops, bill)
			}
			days = append(days, design.DayAmount{Day: day, Amount: dollarsOf(left)})
		}
		return days, drops
	}
	return onPage(ctx, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return design.Showpiece(ctx, design.ShowpieceOpts{
					ID: "cash", Title: kit.Lit("Rent on December 28 takes most of it"), ChooseLabel: kit.Lit("Open the day"), Choose: func(string) {},
					Picture: design.LinePicture(design.LineOpts{
						Line: func(t *rx.Track) []design.DayAmount { days, _ := line(t); return days }, Drops: func(t *rx.Track) []design.LineDrop { _, drops := line(t); return drops },
						Start: func(t *rx.Track) money.Money {
							if more.Get(t) {
								return dollarsOf(2300)
							}
							return dollarsOf(3120.5)
						},
						Keep: rx.Const(dollarsOf(500)), Today: rx.Const(december),
						Mark: func(t *rx.Track) *design.LineMark {
							days, _ := line(t)
							last := days[len(days)-1]
							tone := design.Plain
							if last.Amount.Amount < 50000 {
								tone = design.Bad
							}
							return &design.LineMark{Day: last.Day, Text: design.AmountText(last.Amount) + " left", Tone: tone}
						},
					}),
				})
			},
			func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "change"}, Label: kit.Lit("Spend $820.50"), Variant: kit.Secondary, OnClick: func() { more.Set(!more.Peek()) }})
			},
		}})
	})
}

func comparePart(ctx context.Context, _ *router.Context) h.Node {
	stop := rx.New(3.0)
	debt := func(extra float64) []design.DayAmount {
		var out []design.DayAmount
		owed := 24800.0
		for i := 0; owed > 0 && i < 90; i++ {
			out = append(out, design.DayAmount{Day: time.Date(2026, time.January+time.Month(i), 1, 0, 0, 0, 0, time.UTC), Amount: dollarsOf(owed)})
			owed = owed*1.012 - 520 - extra
		}
		return append(out, design.DayAmount{Day: time.Date(2026, time.January+time.Month(len(out)), 1, 0, 0, 0, 0, time.UTC), Amount: dollarsOf(0)})
	}
	months := func(t *rx.Track) int { return len(debt(stop.Get(t) * 50)) }
	return onPage(ctx, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID: "debt", Title: kit.Lit("What you owe melts away"),
			Control: func(ctx context.Context) h.Node {
				return design.WhatIf(ctx, design.WhatIfOpts{
					ID: "extra", Label: kit.Lit("More each month"), Value: stop, Stops: 11, Format: func(_ *rx.Track, i int) string { return design.AmountText(dollarsOf(float64(i) * 50)) },
					Marks: []kit.SliderMark{{Value: 0, Label: kit.Lit("As now")}, {Value: 4, Label: kit.Lit("What is left over")}},
					Says: func(t *rx.Track) []design.Sentence {
						return []design.Sentence{design.Written(design.Word("a", "Debt free in "), design.Figure("b", fmt.Sprintf("%d months", months(t)), design.Good), design.Word("c", fmt.Sprintf(", %d months sooner.", len(debt(0))-months(t))))}
					},
				})
			},
			Picture: design.LinePicture(design.LineOpts{
				Line: func(t *rx.Track) []design.DayAmount { return debt(stop.Get(t) * 50) }, Other: rx.Const(debt(0)), Name: kit.Lit("With more"), OtherName: kit.Lit("As now"),
			}),
		})
	})
}

func reasonsPart(ctx context.Context, _ *router.Context) h.Node {
	other := rx.New(false)
	return onPage(ctx, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				reasons := func(t *rx.Track) []design.Reason {
					saved := 1240.0
					if other.Get(t) {
						saved = -420
					}
					return []design.Reason{{ID: "saved", Name: "Money saved", Amount: dollarsOf(saved)}, {ID: "markets", Name: "Investments", Amount: dollarsOf(860.12)}, {ID: "home", Name: "Value of the home", Amount: dollarsOf(-300)}, {ID: "debt", Name: "Debt paid", Amount: dollarsOf(515.5)}}
				}
				return design.Showpiece(ctx, design.ShowpieceOpts{
					ID: "reasons", Title: kit.Lit("Most of it is money you saved"), Choose: func(string) {},
					Picture: design.ReasonsPicture(design.ReasonsOpts{
						From: rx.Const(design.Reason{Name: "Nov 30", Amount: dollarsOf(187400)}), Reasons: reasons,
						To: func(t *rx.Track) design.Reason {
							sum := dollarsOf(187400)
							for _, r := range reasons(t) {
								sum.Amount += r.Amount.Amount
							}
							return design.Reason{Name: "Today", Amount: sum}
						},
					}),
				})
			},
			func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "change"}, Label: kit.Lit("Another month"), Variant: kit.Secondary, OnClick: func() { other.Set(!other.Peek()) }})
			},
		}})
	})
}

func pacePart(ctx context.Context, _ *router.Context) h.Node {
	moved := rx.New(false)
	bars := func(t *rx.Track) []design.PaceBar {
		bar := func(id, name string, spent, limit float64) design.PaceBar {
			b := design.PaceBar{ID: id, Name: name, Spent: dollarsOf(spent), Limit: dollarsOf(limit), Elapsed: 71, Says: design.FullAmount(dollarsOf(limit-spent)) + " left"}
			if spent > limit {
				b.Says, b.Tone = design.FullAmount(dollarsOf(spent-limit))+" over", design.Bad
			} else if spent/limit > 0.85 {
				b.Tone = design.Watch
			}
			return b
		}
		by := 0.0
		if moved.Get(t) {
			by = 60
		}
		all := bar("all", "All budgets", 1039.1, 1460)
		all.Whole = true
		return []design.PaceBar{all, bar("food", "Groceries", 638, 600+by), bar("out", "Eating out", 171.2, 190), bar("home", "Home and garden", 88, 400-by), bar("fun", "Fun", 45.9, 120), bar("car", "Fuel and parking", 96, 150)}
	}
	return onPage(ctx, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return design.Showpiece(ctx, design.ShowpieceOpts{ID: "pace", Title: kit.Lit("One budget is faster than the month"), Choose: func(string) {}, Picture: design.PacePicture(bars)})
			},
			func(ctx context.Context) h.Node {
				usual := func(id, name, says string, spent, usual float64) design.PaceBar {
					return design.PaceBar{ID: id, Name: name, Says: says, Spent: dollarsOf(spent), Limit: dollarsOf(usual), Compare: true}
				}
				return design.Showpiece(ctx, design.ShowpieceOpts{ID: "usual", Title: kit.Lit("Eating out cost the most more than usual"), Choose: func(string) {}, Picture: design.PacePicture(rx.Const([]design.PaceBar{
					usual("out", "Eating out", "$120.40 more than usual", 292.2, 171.8), usual("food", "Groceries", "$34.10 less than usual", 415.9, 450), usual("fun", "Fun", "$8.00 more than usual", 53, 45),
				}))})
			},
			func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "change"}, Label: kit.Lit("Move $60.00 to Groceries"), OnClick: func() { moved.Set(!moved.Peek()) }})
			},
		}})
	})
}

func nothingPart(ctx context.Context, _ *router.Context) h.Node {
	return onPage(ctx, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID: "none", Title: kit.Lit("Your net worth over time"), IsEmpty: rx.Const(true),
			Empty:   &widgets.EmptyOpts{Title: kit.Lit("Two days make a line"), Text: kit.Lit("It starts to draw itself tomorrow.")},
			Picture: design.LinePicture(design.LineOpts{Line: rx.Const([]design.DayAmount(nil))}),
		})
	})
}

func movesPart(ctx context.Context, _ *router.Context) h.Node {
	turned, order, amount := rx.New(false), rx.NewEqual([]string{"trip", "roof", "car"}, slices.Equal[[]string]), rx.New(141260)
	names := map[string]string{"trip": "Trip to the lake", "roof": "A new roof", "car": "Car"}
	button := func(ctx context.Context, id, label string, click func()) h.Node {
		return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: id}, Label: kit.Lit(label), Variant: kit.Secondary, OnClick: click})
	}
	return design.Page(ctx, design.PageOpts{
		Title: kit.Msg("web.specimen.title"),
		Opening: func(t *rx.Track) *design.Opening {
			return &design.Opening{Answer: []design.Sentence{
				design.Say("web.specimen.answer", design.Figure("amount", design.AmountText(money.New(int64(amount.Get(t)), "USD")), design.Plain), design.Word("day", "Friday, December 25")),
				design.Written(design.Word("a", "This counts the rent, and keeps $500 for surprises.")),
			}}
		},
		Body: func(ctx context.Context) h.Node {
			panel := func(body func(context.Context) h.Node) func(context.Context) h.Node {
				return func(ctx context.Context) h.Node { return design.Panel(ctx, widgets.PanelOpts{Body: body}) }
			}
			return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node {
					return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
						func(ctx context.Context) h.Node {
							return button(ctx, "amount", "Pay a bill", func() { amount.Set(amount.Peek() - 38045) })
						},
						func(ctx context.Context) h.Node {
							return button(ctx, "turn", "Turn it over", func() { turned.Set(!turned.Peek()) })
						},
						func(ctx context.Context) h.Node {
							return button(ctx, "sort", "Sort", func() { list := slices.Clone(order.Peek()); slices.Reverse(list); order.Set(list) })
						},
						func(ctx context.Context) h.Node {
							return button(ctx, "save", "Save the roof", func() { design.MarkSaved(ctx, "roof") })
						},
					}})
				},
				panel(func(ctx context.Context) h.Node { return design.Stamp(ctx, "specimen", kit.Lit("Paid off")) }),
				func(ctx context.Context) h.Node {
					return design.Turning(ctx, turned.Get, panel(func(context.Context) h.Node { return h.P(h.T("The front, with the figures")) }), panel(func(context.Context) h.Node { return h.P(h.T("The back, with the settings")) }))
				},
				grownTile,
				func(ctx context.Context) h.Node {
					return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Goals"), Rows: func(t *rx.Track) []design.Row {
						var rows []design.Row
						for _, id := range order.Get(t) {
							rows = append(rows, design.Row{ID: id, Title: names[id]})
						}
						return rows
					}})
				},
			}})
		},
	})
}
