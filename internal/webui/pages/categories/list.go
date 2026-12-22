// SPDX-License-Identifier: MIT

package categories

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// sides are spending and income, side by side where there is room.
func (p *page) sides(ctx context.Context, now rx.Getter[categories.Page]) h.Node {
	spending := func(t *rx.Track) categories.Side { return now(t).Spending }
	income := func(t *rx.Track) categories.Side { return now(t).Income }
	return h.IfElse(func(t *rx.Track) bool { return shown(spending(t)) && shown(income(t)) }, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Grid: true, Responsive: widgets.ResponsiveColumns{Base: 1, MD: 1, LG: 2}, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node { return p.side(ctx, now, categories.Spending, spending) },
			func(ctx context.Context) h.Node { return p.side(ctx, now, categories.Income, income) },
		}})
	}, func(ctx context.Context) h.Node {
		return h.IfElse(func(t *rx.Track) bool { return shown(income(t)) },
			func(ctx context.Context) h.Node { return p.side(ctx, now, categories.Income, income) },
			func(ctx context.Context) h.Node { return p.side(ctx, now, categories.Spending, spending) })
	})
}

// shown reports that a side has something to list.
func shown(side categories.Side) bool {
	return len(side.Categories) > 0 || side.Without != nil || side.Elsewhere != nil
}

// side is one list. Its rows add up to its total.
func (p *page) side(ctx context.Context, now rx.Getter[categories.Page], kind categories.Kind, of rx.Getter[categories.Side]) h.Node {
	title := kit.Msg("web.categories." + string(kind))
	return design.Rows(ctx, design.RowsOpts{Label: title, Groups: func(t *rx.Track) []design.Group {
		page, side := now(t), of(t)
		group := design.Group{ID: string(kind), Title: title.Getter(ctx)(t), Note: i18n.T(ctx, "web.categories.since"), Total: &side.Total}
		for _, category := range side.Categories {
			group.Rows = append(group.Rows, p.row(ctx, page.CanEdit, category))
		}
		rest := func(id, href string, of *categories.Rest) {
			if of != nil {
				group.Rows = append(group.Rows, design.Row{ID: id, Href: href, Title: i18n.T(ctx, "web.categories.row."+id), Total: &of.Total})
			}
		}
		rest("none", pageOf("/transactions", "category", "none", "from", page.Since.Format(dayWord), "to", page.Today.Format(dayWord)), side.Without)
		rest("elsewhere."+string(kind), "", side.Elsewhere)
		return []design.Group{group}
	}})
}

// row is one category with everything in it.
func (p *page) row(ctx context.Context, canEdit bool, c categories.Category) design.Row {
	out := figures(ctx, c)
	out.Href = panel{verb: openVerb, id: c.ID}.href()
	if canEdit {
		out.Menu = p.menu(ctx, c)
	}
	return out
}

// figures is a category as it is listed anywhere: its name, what is in it and how it was used.
func figures(ctx context.Context, c categories.Category) design.Row {
	out := design.Row{ID: c.ID, Title: c.Name, Detail: strings.Join(c.InNames, ", ")}
	if c.Own != nil {
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.categories.row.own", i18n.Str("amount", design.AmountText(c.Own.Amount)), i18n.Str("name", c.Name))})
	}
	if c.Deductible {
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.categories.row.tax")})
	}
	switch c.Activity {
	case categories.CameBack:
		out.Reading = i18n.T(ctx, "web.categories.row.back", i18n.Str("amount", design.AmountText(c.Total.Amount)))
	case categories.Dormant:
		out.Reading = i18n.T(ctx, "web.categories.row.last", i18n.Str("month", design.Month(c.LastUsed)))
	case categories.Untouched:
		out.Reading = i18n.T(ctx, "web.categories.row.never")
	default:
		if unknown(c.Total) {
			out.Reading = i18n.T(ctx, "web.categories.row.noRate", i18n.Str("currencies", listed(ctx, c.Total.Missing)))
			break
		}
		out.Total = &c.Total
	}
	return out
}

// unknown reports a total of which nothing could be added up, so that it does not read as nothing.
func unknown(total kernel.Total) bool { return !total.Complete() && total.Amount.IsZero() }

func (p *page) menu(ctx context.Context, c categories.Category) []widgets.MenuEntry {
	entry := func(id string, do func()) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.categories.do." + id), OnSelect: do}
	}
	return []widgets.MenuEntry{
		entry("edit", func() { p.open(panel{verb: editVerb, id: c.ID}) }),
		entry("merge", func() { p.open(panel{verb: mergeVerb, id: c.ID}) }),
		entry("addIn", func() { p.open(panel{verb: openVerb, id: design.OpenNew, partOf: c.ID}) }),
		entry("delete", func() { p.remove(ctx, c) }),
	}
}

// remove deletes a category nothing uses. For one in use it asks which other one takes over.
func (p *page) remove(ctx context.Context, c categories.Category) {
	if c.Used {
		p.open(panel{verb: mergeVerb, id: c.ID})
		return
	}
	movedUp := rx.New("")
	p.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			removed, err := p.area.Remove(ctx, c.ID, c.Stamp)
			movedUp.Set(listed(ctx, removed.MovedUp))
			return removed.Receipt, err
		},
		Done: kit.Fn(func(t *rx.Track) string {
			if names := movedUp.Get(t); names != "" {
				return i18n.T(ctx, "web.categories.did.deleteUp", i18n.Str("names", names))
			}
			return i18n.T(ctx, "web.categories.did.delete")
		}),
		Then: func(kernel.Receipt) { p.leaveRecord(c.ID) },
	})
}

// leaveRecord closes the drawer of a category that is gone.
func (p *page) leaveRecord(id string) {
	if panelAt(p.rc)(rx.Untracked()).id == id {
		p.close()
	}
}
