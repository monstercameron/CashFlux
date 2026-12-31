// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"errors"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// lines adds one transaction after another, for whoever comes home with a few receipts. Below stands
// what was added since the drawer opened, whatever the list behind it shows.
func (p *ledger) lines(ctx context.Context) h.Node {
	added := rx.New("") // the ids, the newest first
	shown := design.ReadBy(ctx, added.Get, func(ctx context.Context, ids string) ([]transactions.Row, error) {
		var rows []transactions.Row
		for _, id := range strings.Fields(ids) {
			details, err := p.area.Transaction(ctx, id)
			switch {
			case err == nil:
				rows = append(rows, details.Row)
			case !errors.Is(err, kernel.ErrNotFound): // or somebody took it back
				return nil, err
			}
		}
		return rows, nil
	})
	rows := design.Field(shown, func(rows []transactions.Row) []transactions.Row { return rows })
	add := func(ctx context.Context, id, line string, asTyped bool) (kernel.Receipt, error) {
		receipt, err := p.area.AddLine(ctx, id, line, asTyped)
		if err == nil {
			added.Set(id + " " + added.Peek())
		}
		return receipt, err
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.QuickAdd(ctx, design.QuickAddOpts{
				Label: kit.Msg("web.transactions.line.label"), Placeholder: kit.Msg("web.transactions.line.example"), Reads: p.reads,
				Add: add, Added: kit.Msg("web.transactions.did.add"),
				Details: func(line string) { p.open(panel{openVerb, design.OpenNew}, lineKey, line) },
			})
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return len(rows(t)) > 0 }, func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Plain: true, Title: kit.Msg("web.transactions.line.added"), Rows: func(t *rx.Track) []design.Row {
					return p.rows(ctx, sheet{Page: transactions.Page{Today: p.today(t)}}, rows(t))
				}})
			})
		},
	}})
}

// reads says what a line will add.
func (p *ledger) reads(ctx context.Context, line string) (string, error) {
	read, err := p.area.Read(ctx, line)
	if err != nil {
		return "", err
	}
	switch {
	case read.Amount != nil:
	case read.Problem == nil || read.Problem.Code == transactions.ProblemNoAmount:
		return i18n.T(ctx, "web.transactions.line.amount"), nil
	default:
		return design.Use(ctx).Problem(&kernel.InvalidError{Problems: []kernel.Problem{*read.Problem}}), nil
	}
	day := design.Day(ctx, read.Day, p.today(rx.Untracked()))
	key := "web.transactions.line.reads"
	switch {
	case read.Category == "" && strings.TrimSpace(read.Payee) == "":
		key = "web.transactions.line.nobody"
		day = design.OnDay(ctx, read.Day, p.today(rx.Untracked()))
	case read.Category == "":
		key = "web.transactions.line.bare"
	}
	if read.ComesIn {
		key += ".in"
	}
	return i18n.T(ctx, key, i18n.Str("amount", design.AmountText(*read.Amount)), design.Named("payee", read.Payee),
		i18n.Str("day", day), design.Named("category", read.Category), design.Named("account", read.Account)), nil
}

// templates are transactions to start from.
func (p *ledger) templates(ctx context.Context) h.Node {
	saved := func(t *rx.Track) []transactions.Template { now, _ := p.opened.Get(t); return now.templates }
	none := func(ctx context.Context) h.Node {
		return design.EmptyState(ctx, widgets.EmptyOpts{
			Title: kit.Msg("web.transactions.tpl.none"), Text: kit.Msg("web.transactions.tpl.help"), Compact: true, HeadingLevel: 3,
		})
	}
	return h.IfElse(func(t *rx.Track) bool { return len(saved(t)) == 0 }, none, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.transactions.templates"), Rows: func(t *rx.Track) []design.Row {
			var rows []design.Row
			for _, template := range saved(t) {
				rows = append(rows, p.template(ctx, template))
			}
			return rows
		}})
	})
}

func (p *ledger) template(ctx context.Context, template transactions.Template) design.Row {
	out := design.Row{
		ID: template.ID, Title: template.Name,
		Actions: []widgets.Action{{ID: "use", Label: kit.Msg("web.transactions.tpl.use"), Variant: kit.Outline, OnClick: func() {
			p.open(panel{openVerb, design.OpenNew}, templateKey, template.ID)
		}}},
		Menu: []widgets.MenuEntry{{ID: "delete", Label: kit.Msg("web.transactions.do.delete"), OnSelect: func() {
			p.run(ctx, "web.transactions.did.templateGone", func(ctx context.Context) (kernel.Receipt, error) { return p.area.RemoveTemplate(ctx, template.ID) })
		}}},
	}
	if template.Category != "" {
		out.Facts = []design.Fact{{Text: template.Category}}
	}
	if template.Amount != nil {
		out.Total = &kernel.Total{Amount: *template.Amount}
		if template.ComesIn {
			out.Tone, out.Signed = design.Good, true
		} else {
			out.Tone = design.Bad
		}
	}
	return out
}
