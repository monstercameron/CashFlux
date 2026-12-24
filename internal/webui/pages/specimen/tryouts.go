// SPDX-License-Identifier: MIT

package specimen

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// answerParts are the parts that answer while somebody fills them in.
func answerParts() []part {
	return []part{
		{"conflict", "A form whose record somebody else changed", conflictPart},
		{"says", "A form that says what saving would do", saysPart},
		{"entries", "A form with lines of its own", entriesPart},
		{"worksheet", "Trying something out", worksheetPart},
		{"amounts", "An amount on every line", amountsPart},
		{"formula", "A formula", formulaPart},
		{"time", "Any time, and what to compare it with", timePart},
		{"quickadd", "Adding from one line", quickAddPart},
		{"record", "A record to read", recordPart},
		{"trend", "Amounts over time", trendPart},
	}
}

// onPage shows a part on a page of its own.
func onPage(ctx context.Context, body func(context.Context) h.Node) h.Node {
	return design.Page(ctx, design.PageOpts{Title: kit.Msg("web.specimen.title"), Body: body})
}

func saved(context.Context, plan) (kernel.Receipt, error) { return kernel.Receipt{}, nil }

func bank(p plan) string                  { return p.Account }
func setBank(p *plan, bank string)        { p.Account = bank }
func name(p plan) string                  { return p.Name }
func setName(p *plan, name string)        { p.Name = name }
func label(id, text string) widgets.Field { return widgets.Field{Name: id, Label: kit.Lit(text)} }

func saysPart(ctx context.Context, rc *router.Context) h.Node {
	return behindPage(ctx, design.DrawerOpts{
		Key:   func(t *rx.Track) string { return rc.Query(t, "view") },
		Close: func() { rc.SetQuery("view", "") },
		Title: func(string) kit.Text { return kit.Lit("Add a bank") },
		Body: func(ctx context.Context, _ string, close func()) h.Node {
			return design.Editor(ctx, design.EditorOpts[plan]{
				Title: kit.Lit("Add a bank"), Initial: plan{Currency: "USD"}, Save: saved, SaveLabel: kit.Lit("Save the bank"), Saved: kit.Lit("Saved."),
				Fields: func(m *validate.TypedForm[plan]) []widgets.FormField[plan] {
					return []widgets.FormField[plan]{
						design.PickInput(m, label("bank", "Bank"), bank, setBank, func(context.Context, plan) ([]kit.Option, error) {
							return choices(map[string]string{"Harbor Bank": "Harbor Bank", "Hill Savings": "Hill Savings"}, "Harbor Bank", "Hill Savings"), nil
						}, design.Free),
						design.TextInput(m, label("name", "Name"), name, setName),
					}
				},
				Links: []widgets.Action{{ID: "file", Label: kit.Lit("Read it from a file instead")}},
				Says: func(_ context.Context, p plan) ([]design.Sentence, error) {
					return []design.Sentence{design.Say("web.specimen.answer", design.Figure("amount", "$212", design.Plain), design.Word("day", "you hear from "+p.Account))}, nil
				},
				SaysFirst: true, History: true, Actions: []widgets.Action{{ID: "later", Label: kit.Lit("Not now")}}, Close: close,
			})
		},
	})
}

type share struct {
	For    string
	Amount *money.Money
}

type purchase struct{ Shares []share }

func dollars(share) string { return "USD" }

func entriesPart(ctx context.Context, rc *router.Context) h.Node {
	ten := new(money.New(4000, "USD"))
	return behindPage(ctx, design.DrawerOpts{
		Key:   func(t *rx.Track) string { return rc.Query(t, "view") },
		Close: func() { rc.SetQuery("view", "") },
		Title: func(string) kit.Text { return kit.Lit("Split a purchase") },
		Body: func(ctx context.Context, _ string, close func()) h.Node {
			return design.Editor(ctx, design.EditorOpts[purchase]{
				Title: kit.Lit("Split a purchase"), Initial: purchase{Shares: []share{{"Food", ten}, {"Soap and paper towels", nil}}},
				Fields: func(m *validate.TypedForm[purchase]) []widgets.FormField[purchase] {
					return []widgets.FormField[purchase]{design.EntriesInput(m, label("shares", "Parts"),
						func(p purchase) []share { return p.Shares }, func(p *purchase, shares []share) { p.Shares = shares }, func() share { return share{} },
						shareFields, design.EntriesOpts[share]{Add: kit.Lit("Add a part"), Min: 1, Move: true, Status: func(_ context.Context, shares []share) string {
							return fmt.Sprintf("%d parts, $8.20 left to split", len(shares))
						}})}
				},
				Save:      func(context.Context, purchase) (kernel.Receipt, error) { return kernel.Receipt{}, nil },
				SaveLabel: kit.Lit("Save the parts"), Saved: kit.Lit("Saved."), Close: close,
			})
		},
	})
}

func shareFields(m *validate.TypedForm[share]) []widgets.FormField[share] {
	what := label("for", "For")
	what.Required = true
	return []widgets.FormField[share]{
		design.TextInput(m, what, func(s share) string { return s.For }, func(s *share, v string) { s.For = v }),
		design.AmountInput(m, label("amount", "Amount"), func(s share) *money.Money { return s.Amount }, func(s *share, v *money.Money) { s.Amount = v }, dollars),
	}
}

func worksheetPart(ctx context.Context, _ *router.Context) h.Node {
	kept := rx.NewEqual(plan{Currency: "USD", Amount: new(money.New(20000, "USD"))}, nil)
	return onPage(ctx, func(ctx context.Context) h.Node {
		return design.Worksheet(ctx, design.WorksheetOpts[plan]{
			Title: kit.Lit("What if you pay more"),
			Fields: func(m *validate.TypedForm[plan]) []widgets.FormField[plan] {
				return []widgets.FormField[plan]{
					design.AmountInput(m, label("extra", "More each month"), func(p plan) *money.Money { return p.Amount }, func(p *plan, v *money.Money) { p.Amount = v }, func(plan) string { return "USD" }),
					design.PercentInput(m, label("rate", "Interest a year"), func(p plan) *int { return p.Rate }, func(p *plan, v *int) { p.Rate = v }),
				}
			},
			Result: func(_ context.Context, p plan) ([]design.Sentence, error) {
				extra := "nothing"
				if p.Amount != nil {
					extra = design.AmountText(*p.Amount)
				}
				return []design.Sentence{design.Say("web.specimen.answer", design.Figure("amount", extra, design.Good), design.Word("day", "March 2029"))}, nil
			},
			Notes: func(context.Context, plan) []string {
				return []string{"This counts the interest of today."}
			},
			Link:  &widgets.Action{ID: "debt", Label: kit.Lit("See all debts")},
			Saved: kept.Get, SaveLabel: kit.Lit("Keep this plan"), Done: kit.Lit("Kept."),
			Save: func(_ context.Context, p plan) (kernel.Receipt, error) { kept.Set(p); return kernel.Receipt{}, nil },
		})
	})
}

func amountsPart(ctx context.Context, _ *router.Context) h.Node {
	rows := rx.NewEqual([]design.AmountRow{
		{ID: "trip", Title: "Trip to the lake", Detail: "$400 to go", Currency: "USD", Amount: new(money.New(5000, "USD")), Note: "Done in August"},
		{ID: "roof", Title: "A new roof before the winter storms arrive", Detail: "$11,200 to go", Currency: "USD", Amount: new(money.New(990000, "USD")), Note: "More than you have", NoteTone: design.Bad},
		{ID: "car", Title: "Car", Currency: "USD"},
	}, nil)
	return onPage(ctx, func(ctx context.Context) h.Node {
		return design.AmountRows(ctx, design.AmountRowsOpts{
			Label: kit.Lit("Goals"), Rows: rows.Get, OnChange: func(string, *money.Money) {},
			Field: func(r design.AmountRow) kit.Text { return kit.Lit("Amount for " + r.Title) },
		})
	})
}

func formulaPart(ctx context.Context, _ *router.Context) h.Node {
	return onPage(ctx, func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[plan]{
			Initial: plan{Name: "spending / incme"}, Save: saved, SaveLabel: kit.Lit("Save the figure"), Saved: kit.Lit("Saved."),
			Fields: func(m *validate.TypedForm[plan]) []widgets.FormField[plan] {
				return []widgets.FormField[plan]{design.FormulaInput(m, label("formula", "Formula"), name, setName,
					func(context.Context) ([]widgets.ExpressionIdentifier, error) {
						return []widgets.ExpressionIdentifier{{Name: "income", Description: kit.Lit("Income this month")}, {Name: "spending", Description: kit.Lit("Spending this month")}}, nil
					},
					func(_ context.Context, p plan) (design.FormulaCheck, error) {
						if at := strings.Index(p.Name, "incme"); at >= 0 {
							return design.FormulaCheck{Problem: &kernel.Problem{Code: "kernel.notFound"}, Start: at, End: at + 5}, nil
						}
						return design.FormulaCheck{Result: kit.Lit("0.62")}, nil
					})}
			},
		})
	})
}

func timePart(ctx context.Context, rc *router.Context) h.Node {
	return design.Page(ctx, design.PageOpts{
		Title: kit.Msg("web.specimen.title"),
		Scope: func(ctx context.Context) h.Node {
			return design.TimeShown(ctx, rc, design.RangeOpts{
				Today: rx.Const(time.Date(2026, time.September, 14, 0, 0, 0, 0, time.UTC)), First: rx.Const(time.Date(2024, time.March, 3, 0, 0, 0, 0, time.UTC)),
				Shown: design.RangeOf(rc), Against: true,
			})
		},
	})
}
