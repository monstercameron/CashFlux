// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestAmountRows(t *testing.T) {
	var mu sync.Mutex
	changed := map[string]string{}
	heard := func(id string) string {
		mu.Lock()
		defer mu.Unlock()
		return changed[id]
	}
	rows := rx.NewEqual([]design.AmountRow{
		{ID: "trip", Title: "Trip", Detail: "$400 to go", Currency: "USD", Amount: new(money.New(5000, "USD"))},
		{ID: "roof", Title: "Roof", Currency: "JPY"},
	}, nil)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.AmountRows(ctx, design.AmountRowsOpts{
			Label: kit.Lit("Goals"), Rows: rows.Get, Field: func(r design.AmountRow) kit.Text { return kit.Lit("Amount for " + r.Title) },
			OnChange: func(id string, amount *money.Money) {
				mu.Lock()
				defer mu.Unlock()
				if changed[id] = "nothing"; amount != nil {
					changed[id] = design.AmountText(*amount)
				}
			},
		})
	})
	trip, roof := s.Find("textbox", "Amount for Trip"), s.Find("textbox", "Amount for Roof")
	if got := trip.Value(); got != "50.00" {
		t.Errorf("the trip has %q", got)
	}
	s.User.Clear(trip)
	s.WaitFor("no amount", func() bool { return heard("trip") == "nothing" })
	s.User.Type(trip, "70.5")
	s.WaitFor("the new amount", func() bool { return heard("trip") == "$70.50" })
	s.User.Type(roof, "3000")
	s.WaitFor("yen", func() bool { return heard("roof") == "¥3,000" })
	next := rows.Peek()
	rows.Set([]design.AmountRow{{ID: "trip", Title: "Trip", Note: "Reached by May", NoteTone: design.Good, Currency: "USD", Amount: new(money.New(8000, "USD"))}, next[1]})
	s.WaitFor("the answer of the page", func() bool { return strings.Contains(s.Text(), "Reached by May") && trip.Value() == "80.00" })
}

type tile struct{ Formula string }

func TestFormulaInput(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[tile]{
			Initial: tile{"income"}, SaveLabel: kit.Lit("Save"), Save: func(context.Context, tile) (kernel.Receipt, error) { return kernel.Receipt{}, nil },
			Fields: func(m *validate.TypedForm[tile]) []widgets.FormField[tile] {
				return []widgets.FormField[tile]{design.FormulaInput(m, field("formula", "Formula"),
					func(t tile) string { return t.Formula }, func(t *tile, v string) { t.Formula = v },
					func(context.Context) ([]widgets.ExpressionIdentifier, error) {
						return []widgets.ExpressionIdentifier{{ID: "food", Name: "spent_on_food", Group: "Spending", Description: kit.Lit("Spent on food")}}, nil
					},
					func(_ context.Context, t tile) (design.FormulaCheck, error) {
						switch {
						case strings.Contains(t.Formula, "nothing"):
							return design.FormulaCheck{}, errors.New("not now")
						case strings.HasSuffix(t.Formula, "*"):
							return design.FormulaCheck{Problem: &kernel.Problem{Field: "formula", Code: "web.form.tooLarge"}, Start: len(t.Formula) - 1, End: len(t.Formula)}, nil
						}
						return design.FormulaCheck{Result: kit.Lit("That is " + t.Formula)}, nil
					})}
			},
		})
	})
	s.WaitFor("the result", func() bool { return strings.Contains(s.Text(), "That is income") })
	s.Fill("Formula", "income *")
	s.WaitFor("the problem", func() bool { marks := s.QueryAll("mark"); return len(marks) == 1 && marks[0].Text() == "*" })
	s.User.Press(s.Field("Insert a figure"), "ArrowDown")
	s.WaitFor("the figures", func() bool { return len(s.QueryAll(`[role="option"]`)) == 1 })
	s.User.Click(s.QueryAll(`[role="option"]`)[0])
	s.WaitFor("the figure in the formula", func() bool { return strings.Contains(s.Text(), "spent_on_food") && len(s.QueryAll("mark")) == 0 })
}
