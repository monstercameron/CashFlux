// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// openCopies is the drawer with the snapshots that earlier versions of the app kept.
const openCopies = "copies"

func (r *report) copies(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
	data := design.Read(ctx, r.area.Copies)
	return design.Load(ctx, design.LoadOpts[[]reports.Copy]{
		Data: data, Lines: 6, Empty: func(all []reports.Copy) bool { return len(all) == 0 }, EmptyView: &widgets.EmptyOpts{Title: kit.Msg("web.reports.copies.none"), HeadingLevel: 3},
		View: func(ctx context.Context, all rx.Getter[[]reports.Copy]) h.Node {
			return h.Fragment(h.P(ds.Muted, kit.Msg("web.reports.copies.says").Node(ctx)),
				h.ForSlice(all, func(c reports.Copy) string { return c.ID }, func(a, b reports.Copy) bool { return a.ID == b.ID },
					func(_ context.Context, item rx.Read[reports.Copy], _ rx.Read[int]) h.Node {
						return h.Key(func(t *rx.Track) copyShape { p := page(t); return copyShape{p.Today, p.CanEdit} }, func(ctx context.Context, now copyShape) h.Node {
							return r.copy(ctx, now, item.Peek())
						})
					}))
		},
	})
}

// copyShape is what a snapshot is drawn for. The snapshot itself never changes.
type copyShape struct {
	today   time.Time
	canEdit bool
}

func (r *report) copy(ctx context.Context, now copyShape, c reports.Copy) h.Node {
	fact := func(key, value string) widgets.Description {
		return widgets.Description{Term: kit.Msg(key), Value: kit.Lit(value)}
	}
	return design.Panel(ctx, widgets.PanelOpts{Title: kit.Lit(c.Name), HeadingLevel: 3, Body: func(ctx context.Context) h.Node {
		parts := []h.Item{
			widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: []widgets.Description{
				fact("web.reports.copies.kept", design.DayAlone(ctx, c.Kept, now.today)), fact("web.reports.camein", design.AmountText(c.In)),
				fact("web.reports.wentout", design.AmountText(c.Out)), fact("web.reports.kept", design.AmountText(c.Left)),
			}}),
		}
		list := func(title kit.Text, lines []reports.Line) {
			if len(lines) > 0 {
				parts = append(parts, design.Rows(ctx, design.RowsOpts{Label: title, Title: title, Plain: true, Rows: rx.Const(copiedRows(ctx, lines))}))
			}
		}
		list(kit.Msg("web.reports.parts.categories"), c.Categories)
		list(kit.Msg("web.reports.parts.shops"), c.Shops)
		if now.canEdit {
			parts = append(parts, h.Div(design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{Size: kit.SizeSm, Disabled: r.change.IsBusy, AriaLabel: kit.Msg("web.reports.copies.deleteOf", i18n.Str("name", c.Name))},
				Label:  kit.Msg("web.reports.copies.delete"), Variant: kit.Outline,
				OnClick: func() {
					r.change.Run(design.RunOpts{Done: kit.Msg("web.reports.copies.deleted"), Do: func(ctx context.Context) (kernel.Receipt, error) { return r.area.RemoveCopy(ctx, c.ID) }})
				},
			})))
		}
		return h.Fragment(parts...)
	}})
}

func copiedRows(ctx context.Context, lines []reports.Line) []design.Row {
	rows := make([]design.Row, len(lines))
	for i, line := range lines {
		rows[i] = design.Row{ID: lineKey(line), Title: lineName(ctx, line, reports.ByCategory), Total: &kernel.Total{Amount: line.Amount}}
	}
	return rows
}
