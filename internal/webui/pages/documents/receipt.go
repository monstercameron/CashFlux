// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// restID stands in the address for what the lines of a receipt leave open.
const restID = "rest"

// receipt lists what was bought, each with its category, and what is left up to the total.
func (r *review) receipt(context.Context) h.Node {
	return h.If(func(t *rx.Track) bool { return r.now(t).Receipt != nil }, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{
			Title: kit.Msg("web.documents.receipt"),
			Total: func(t *rx.Track) *kernel.Total {
				if sheet := r.now(t).Receipt; sheet != nil {
					return &kernel.Total{Amount: sheet.Total}
				}
				return nil
			},
			Rows: func(t *rx.Track) []design.Row { return r.receiptRows(ctx, r.now(t)) },
		})
	})
}

func (r *review) receiptRows(ctx context.Context, now documents.Review) []design.Row {
	sheet := now.Receipt
	if sheet == nil {
		return nil
	}
	href := func(id string) string {
		if !now.CanEdit {
			return ""
		}
		return "?" + lineKey + "=" + url.QueryEscape(id)
	}
	var out []design.Row
	for _, line := range sheet.Lines {
		category := line.Category
		var actions []widgets.Action
		var actionLabels []kit.Text
		if category == "" {
			if line.ProposedCategory != "" {
				category = i18n.T(ctx, "web.documents.line.proposed", design.Named("category", line.ProposedCategory))
				if now.CanEdit && line.ProposedCategoryID != "" {
					actions = []widgets.Action{r.accepting(ctx, line.ID, line.ProposedCategoryID)}
					actionLabels = []kit.Text{kit.Msg("web.documents.do.accept.of", design.Named("name", line.Text))}
				}
			} else {
				category = i18n.T(ctx, "web.documents.line.noCategory")
			}
		}
		out = append(out, design.Row{ID: line.ID, Title: line.Text, Href: href(line.ID), Facts: plainFacts(category), Total: &kernel.Total{Amount: line.Amount}, Actions: actions, ActionLabels: actionLabels})
	}
	if !sheet.Rest.IsZero() {
		out = append(out, design.Row{
			ID: restID, Title: i18n.T(ctx, "web.documents.receipt.rest"), Href: href(restID), Total: &kernel.Total{Amount: sheet.Rest},
			Note: i18n.T(ctx, "web.documents.receipt.restNote"), NoteTone: design.Watch,
		})
	}
	return out
}

// filed is the category of one line of a receipt, as a form keeps it.
type filed struct{ category string }

// filing is the form for the category of a line of a receipt.
func (r *review) filing(ctx context.Context, id, category string, close func()) h.Node {
	return design.Editor(ctx, design.EditorOpts[filed]{
		Initial: filed{category}, Close: close, SaveLabel: kit.Msg("web.documents.form.save"), Saved: kit.Msg("web.documents.did.save"),
		Equal: func(a, b filed) bool { return a == b },
		Fields: func(model *validate.TypedForm[filed]) []widgets.FormField[filed] {
			return []widgets.FormField[filed]{design.PickInput(model, widgets.Field{Name: "category", Label: kit.Msg("web.documents.form.category")},
				func(f filed) string { return f.category }, func(f *filed, v string) { f.category = v },
				func(context.Context, filed) ([]kit.Option, error) {
					return choices(r.now(rx.Untracked()).Categories), nil
				})}
		},
		Save: func(ctx context.Context, f filed) (kernel.Receipt, error) {
			defer r.refresh()
			if id == restID {
				return r.area.FileRest(ctx, r.id, f.category)
			}
			return r.area.Categorize(ctx, r.id, f.category, id)
		},
	})
}
