// SPDX-License-Identifier: MIT

package rules

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// fewTried is how many transactions of a trial are in sight before somebody asks for the rest.
const fewTried = 4

// tried are the transactions a form is about, one by one: those that saving would change, or those
// a rule fits while it leaves them as they are.
type tried struct {
	fitting []rules.Transaction
	changes []rules.Changed
	// always says that the changes go all the way back, while what a rule fits is of the last 12 months.
	always bool
}

func (t tried) any() bool { return len(t.fitting)+len(t.changes) > 0 }

// trial tries out what one form describes, and keeps the newest result for the list in that form.
type trial struct {
	page   *page
	newest *rx.Signal[*tried]
}

func (p *page) trial() trial { return trial{p, rx.New(&tried{})} }

// remember keeps a result, unless a newer one has been asked for.
func (t trial) remember(ctx context.Context, now tried) {
	design.WhenHeard(ctx, func() { t.newest.Set(&now) })
}

// triedField lists the transactions of the trial at the end of a form.
func triedField[T any](of trial) widgets.FormField[T] {
	return widgets.FormField[T]{Field: widgets.Field{Name: "tried", Label: kit.Msg("web.rules.tried"), Span: -1, Render: func(context.Context, widgets.FieldBinding) h.Node {
		return h.If(func(t *rx.Track) bool { return of.newest.Get(t).any() }, func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.rules.tried"), Plain: true, Limit: fewTried, Groups: func(t *rx.Track) []design.Group {
				s, _ := of.page.data.Get(t)
				return of.newest.Get(t).groups(ctx, s)
			}})
		})
	}}}
}

// groups keeps what goes to another category apart from what only gets a tag or another detail, so that
// "24 can be filed" is not followed by a list of 63.
func (t tried) groups(ctx context.Context, s sheet) []design.Group {
	row := func(of rules.Transaction, facts ...string) design.Row {
		out := design.Row{ID: of.ID, Title: of.Payee, Total: &kernel.Total{Amount: of.Amount}, Signed: true, Facts: []design.Fact{{Text: design.DayAlone(ctx, of.Day, s.Today)}}}
		for _, fact := range facts {
			if fact != "" {
				out.Facts = append(out.Facts, design.Fact{Text: fact})
			}
		}
		return out
	}
	if len(t.changes) == 0 {
		fits := design.Group{ID: "fits", Title: say(ctx, "tried.fits"), Note: say(ctx, "tried.recent"), Count: len(t.fitting)}
		for _, each := range t.fitting {
			fits.Rows = append(fits.Rows, row(each, categoryOf(ctx, each)))
		}
		return []design.Group{fits}
	}
	moved, other := design.Group{ID: "moved", Title: say(ctx, "tried.moved")}, design.Group{ID: "other", Title: say(ctx, "tried.other")}
	for _, change := range t.changes {
		to, into := moves(ctx, change), &moved
		if to == "" {
			into = &other
		}
		into.Rows = append(into.Rows, row(change.Transaction, append([]string{to}, alsoDoes(ctx, change.Does)...)...))
		into.Count++
	}
	var out []design.Group
	for _, group := range []design.Group{moved, other} {
		if group.Count > 0 {
			out = append(out, group)
		}
	}
	if t.always {
		out[0].Note = say(ctx, "tried.always")
	}
	return out
}

// moves says into which category a change puts a transaction, "" when it stays where it is.
func moves(ctx context.Context, change rules.Changed) string {
	to := change.Does.Category
	switch from := change.Transaction.Category; {
	case to.ID == "" && to.Name == "":
		return ""
	case from.ID == "" || from.Gone:
		return say(ctx, "tried.into", i18n.Str("category", to.Name))
	default:
		return say(ctx, "tried.moves", i18n.Str("from", from.Name), i18n.Str("to", to.Name))
	}
}
