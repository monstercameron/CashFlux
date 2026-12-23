// SPDX-License-Identifier: MIT

package specimen

import (
	"context"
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

func recordPart(ctx context.Context, rc *router.Context) h.Node {
	paid := func(day, text string) h.Node {
		return h.P(h.T(day + ": " + text))
	}
	return behindPage(ctx, design.DrawerOpts{
		Key:   func(t *rx.Track) string { return rc.Query(t, "view") },
		Close: func() { rc.SetQuery("view", "") },
		Title: func(string) kit.Text { return kit.Lit("Groceries") },
		Body: func(ctx context.Context, _ string, close func()) h.Node {
			return design.Record(ctx, design.RecordOpts{
				Answer: rx.Const([]design.Sentence{design.Say("web.specimen.answer", design.Figure("amount", "$212", design.Plain), design.Word("day", "September 30"))}),
				Attention: rx.Const([]design.Attention{{ID: "slow", Tone: design.Watch, Text: design.Say("web.specimen.answer", design.Word("amount", "only $8 a day"), design.Word("day", "the end of the month")),
					Action: widgets.Action{ID: "cover", Label: kit.Lit("Move money here")}}}),
				Main:    &widgets.Action{ID: "edit", Label: kit.Lit("Edit"), Variant: kit.Secondary},
				Actions: []widgets.Action{{ID: "all", Label: kit.Lit("All 14 transactions")}},
				More:    []widgets.MenuEntry{{ID: "archive", Label: kit.Lit("Archive")}, {ID: "delete", Label: kit.Lit("Delete"), Tone: widgets.ToneDanger}},
				OnMore:  func(string) {},
				Sections: []design.Section{
					{Title: kit.Lit("Lately"), Body: func(context.Context) h.Node {
						return h.Div(paid("Sep 12", "Corner market, $48.20"), paid("Sep 9", "Harbor bakery, $12.75"))
					}},
					{Title: kit.Lit("Note"), Body: func(context.Context) h.Node {
						return h.P(h.T("The market takes cash only on Saturdays."))
					}},
				},
				Close: close,
			})
		},
	})
}

func quickAddPart(ctx context.Context, _ *router.Context) h.Node {
	return design.Page(ctx, design.PageOpts{Title: kit.Msg("web.specimen.title"), Body: func(ctx context.Context) h.Node {
		return design.QuickAdd(ctx, design.QuickAddOpts{
			Label: kit.Lit("Add a to-do"), Placeholder: kit.Lit("Call the insurer friday"),
			Reads: func(_ context.Context, line string) (string, error) {
				return "Adds “" + line + "”, due Friday.", nil
			},
			Add: func(context.Context, string, string, bool) (kernel.Receipt, error) {
				return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "title", Code: "kernel.notFound"}}}
			},
			Added: kit.Lit("Added."), Details: func(string) {},
		})
	}})
}

// trendPart draws a line that crosses zero, one with what is expected, and too little to draw.
func trendPart(ctx context.Context, _ *router.Context) h.Node {
	months := func(first time.Month, cents ...int64) rx.Getter[[]design.DayAmount] {
		var out []design.DayAmount
		for i, amount := range cents {
			out = append(out, design.DayAmount{Day: time.Date(2026, first+time.Month(i), 1, 0, 0, 0, 0, time.UTC), Amount: money.New(amount, "USD")})
		}
		return rx.Const(out)
	}
	return design.Page(ctx, design.PageOpts{Title: kit.Msg("web.specimen.title"), Body: func(ctx context.Context) h.Node {
		return h.Fragment(
			design.Trend(ctx, design.TrendOpts{
				Title: kit.Lit("Up $2,140 since January"), Name: kit.Lit("You own more than you owe"),
				Past: months(1, -120000, -64000, -81000, 15000, 42000, 94000), Expected: months(7, 118000, 150000, 171000),
			}),
			design.Trend(ctx, design.TrendOpts{
				Title: kit.Lit("Spent this year and last year"), Name: kit.Lit("This year"), OtherName: kit.Lit("Last year"),
				Past: months(1, 210000, 198000, 240000, 225000, 231000), Other: months(1, 190000, 205000, 221000, 260000, 248000, 239000, 251000),
			}),
			design.Trend(ctx, design.TrendOpts{Title: kit.Lit("Since yesterday"), Past: months(1, 5000)}),
			design.Trend(ctx, design.TrendOpts{Title: kit.Lit("In a tile that leads on"), Past: months(1, 5000, 6400, 6100, 7900), Small: true}),
		)
	}})
}

// conflictPart is a form whose record somebody else changed. Saving it asks which version to keep.
func conflictPart(ctx context.Context, rc *router.Context) h.Node {
	return behindPage(ctx, design.DrawerOpts{
		Key:   func(t *rx.Track) string { return rc.Query(t, "view") },
		Close: func() { rc.SetQuery("view", "") },
		Title: func(string) kit.Text { return kit.Lit("Change the plan") },
		Body: func(ctx context.Context, _ string, close func()) h.Node {
			save := func(context.Context, plan) (kernel.Receipt, error) { return kernel.Receipt{}, kernel.ErrConflict }
			return design.Editor(ctx, design.EditorOpts[plan]{
				Title: kit.Lit("Change the plan"), Initial: holiday(), Fields: planFields, Save: save,
				Reload: func(context.Context) (plan, func(context.Context, plan) (kernel.Receipt, error), error) {
					theirs := holiday()
					theirs.Name, theirs.Account, theirs.People = "Summer at the lake with everyone", "savings", []string{"ana", "ben", "caro"}
					theirs.Amount, theirs.Rate, theirs.Shared = new(money.New(98000, "USD")), nil, false
					return theirs, save, nil
				},
				SaveLabel: kit.Lit("Save the plan"), Saved: kit.Lit("Saved."), Close: close,
			})
		},
	})
}
