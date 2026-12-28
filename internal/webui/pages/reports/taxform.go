// SPDX-License-Identifier: MIT

package reports

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// drawer asks for what the estimate needs.
func (x *taxes) drawer(ctx context.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key: rx.At(x.rc.Query, design.OpenKey), Ready: x.data.Ready,
		Close: func() { design.CloseDrawer(x.rc) },
		Title: func(string) kit.Text {
			return kit.Fn(func(t *rx.Track) string {
				tax, _ := x.data.Get(t)
				return i18n.T(ctx, "web.reports.tax.title", i18n.Int("year", tax.Draft.Year))
			})
		},
		Body: func(ctx context.Context, word string, close func()) h.Node {
			now := x.data.Follow(ctx, func(reports.Tax) bool { return x.rc.PeekQuery(design.OpenKey) == word })
			return design.Anew(ctx, now, nil, func(ctx context.Context, tax reports.Tax) h.Node {
				if word == openTaxes && !tax.CanEdit && !tax.NoRules {
					return design.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx)})
				}
				if word != openTaxes || !tax.CanEdit || tax.NoRules {
					return design.Gone(ctx, close)
				}
				return x.form(ctx, tax, close)
			})
		},
	})
}

func (x *taxes) form(ctx context.Context, tax reports.Tax, close func()) h.Node {
	saving := func(stamp kernel.Stamp) func(context.Context, reports.TaxDraft) (kernel.Receipt, error) {
		return func(ctx context.Context, draft reports.TaxDraft) (kernel.Receipt, error) {
			return x.area.EditTax(ctx, reports.TaxEdit{TaxDraft: draft, Stamp: stamp})
		}
	}
	return design.Editor(ctx, design.EditorOpts[reports.TaxDraft]{
		Initial: tax.Draft, Close: close, Save: saving(tax.Stamp), SaveLabel: kit.Msg("web.reports.tax.save"), Saved: kit.Msg("web.reports.tax.saved"),
		Reload: func(ctx context.Context) (reports.TaxDraft, func(context.Context, reports.TaxDraft) (kernel.Receipt, error), error) {
			newest, err := x.area.Tax(ctx, tax.Draft.Year)
			return newest.Draft, saving(newest.Stamp), err
		},
		Fields: func(model *validate.TypedForm[reports.TaxDraft]) []widgets.FormField[reports.TaxDraft] {
			return taxFields(ctx, model, tax)
		},
	})
}

func taxFields(ctx context.Context, model *validate.TypedForm[reports.TaxDraft], tax reports.Tax) []widgets.FormField[reports.TaxDraft] {
	type draft = reports.TaxDraft
	currency := func(draft) string { return tax.Deductible.Amount.Currency }
	amount := func(name string, label, help kit.Text, at func(*draft) **money.Money) widgets.FormField[draft] {
		return design.AmountInput(model, widgets.Field{Name: name, Label: label, Help: help},
			func(d draft) *money.Money { return *at(&d) }, func(d *draft, m *money.Money) { *at(d) = m }, currency)
	}
	fields := []widgets.FormField[draft]{
		design.ListInput(model, widgets.Field{Name: "incomeCategoryIds", Label: kit.Msg("web.reports.tax.which"), Help: kit.Msg("web.reports.tax.which.help")},
			func(d draft) []string { return d.IncomeCategoryIDs }, func(d *draft, ids []string) { d.IncomeCategoryIDs = ids }, records(tax.Income)),
		design.PercentInput(model, widgets.Field{Name: "rate", Label: kit.Msg("web.reports.tax.rate")},
			func(d draft) *int { return d.Rate }, func(d *draft, rate *int) { d.Rate = rate }),
		amount("lastTax", kit.Msg("web.reports.tax.last"), kit.Msg("web.reports.tax.last.help"), func(d *draft) **money.Money { return &d.LastTax }),
		amount("lastIncome", kit.Msg("web.reports.tax.lastIncome"), kit.Text{}, func(d *draft) **money.Money { return &d.LastIncome }),
		design.SwitchInput(model, widgets.Field{Name: "separate", Label: kit.Msg("web.reports.tax.separate")},
			func(d draft) bool { return d.Separate }, func(d *draft, on bool) { d.Separate = on }),
	}
	for i, day := range tax.DueDays {
		fields = append(fields, amount("sent."+design.Decimal(int64(i), 0), kit.Msg("web.reports.tax.sentBy", i18n.Str("day", design.Day(ctx, day, tax.Today))), kit.Text{},
			func(d *draft) **money.Money { return &d.Sent[i] }))
	}
	return fields
}
