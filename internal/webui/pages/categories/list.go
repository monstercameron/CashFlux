// SPDX-License-Identifier: MIT

package categories

import (
	"context"
	"slices"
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
		return design.Pair(ctx,
			func(ctx context.Context) h.Node { return p.side(ctx, now, categories.Spending, spending) },
			func(ctx context.Context) h.Node { return p.side(ctx, now, categories.Income, income) },
		)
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
	return design.Rows(ctx, design.RowsOpts{
		Label: title, OnFold: p.fold,
		MissingSaid: func(t *rx.Track) bool { return len(now(t).Missing) > 0 },
		Groups: func(t *rx.Track) []design.Group {
			page, side := now(t), of(t)
			shows := showing{canEdit: page.CanEdit, all: p.loadedSearch.Get(t) != "", unfolded: p.unfolded(t)}
			note := i18n.T(ctx, "web.categories.since")
			if shows.all {
				note = i18n.T(ctx, "web.categories.since.filtered."+string(kind))
			}
			group := design.Group{ID: string(kind), Fixed: true, Title: title.Getter(ctx)(t), Note: note, Total: &side.Total}
			for _, category := range side.Categories {
				group.Rows = append(group.Rows, p.row(ctx, shows, category))
			}
			rest := func(id, href string, of *categories.Rest) {
				if of != nil {
					group.Rows = append(group.Rows, design.Row{ID: id, Href: href, Title: i18n.T(ctx, "web.categories.row."+id), Total: &of.Total})
				}
			}
			sideName := "spending"
			if kind == categories.Income {
				sideName = "income"
			}
			rest("none", pageOf("/transactions", "category", "none", "side", sideName, "from", page.Since.Format(dayWord), "to", page.Today.Format(dayWord)), side.Without)
			rest("elsewhere."+string(kind), pageOf("/transactions", "elsewhere", string(kind), "from", page.Since.Format(dayWord), "to", page.Today.Format(dayWord)), side.Elsewhere)
			return []design.Group{group}
		},
	})
}

// showing says how a list shows its categories. A search shows everything it found.
type showing struct {
	canEdit, all bool
	unfolded     []string
}

// row is one category, with what is in it below it.
func (p *page) row(ctx context.Context, shows showing, c categories.Category) design.Row {
	out := figures(ctx, c)
	out.Href = panel{verb: openVerb, id: c.ID}.href()
	if len(c.In) > 0 {
		out.Folded = !shows.all && !slices.Contains(shows.unfolded, c.ID)
		out.FoldLabel = i18n.T(ctx, "web.categories.row.fold", nameArg(c.Name))
		for _, in := range c.In {
			out.Rows = append(out.Rows, p.row(ctx, shows, in))
		}
	}
	if len(c.In) > 0 && !out.Folded {
		out.Detail = "" // its rows say it
	} else if twin := slices.IndexFunc(c.In, func(in categories.Category) bool { return in.Twin }); twin >= 0 && !c.Twin {
		out.Note, out.NoteTone = i18n.T(ctx, "web.categories.row.twinIn", nameArg(c.In[twin].Name)), design.Watch
	}
	if shows.canEdit {
		out.Menu = p.menu(ctx, func() categories.Category { return c })
	}
	return out
}

// figures is a category as it is listed anywhere: its name, what is in it and how it was used.
func figures(ctx context.Context, c categories.Category) design.Row {
	out := design.Row{ID: c.ID, Title: c.Name, Sign: c.Icon, Detail: strings.Join(c.InNames, i18n.T(ctx, "web.categories.sep"))}
	if c.Twin {
		out.Note, out.NoteTone = i18n.T(ctx, "web.categories.row.twin"), design.Watch
	}
	if c.Percent > 0 {
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.categories.row.share."+string(c.Kind), i18n.Int("percent", c.Percent))})
		out.Shares = shares(c)
	}
	if c.Own != nil {
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.categories.row.own", i18n.Str("amount", design.AmountText(c.Own.Amount)), design.Named("name", c.Name))})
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
			out.Reading = i18n.T(ctx, "web.categories.row.noRate", i18n.Str("currencies", design.Listed(ctx, c.Total.Missing)))
			break
		}
		// The page says once what a missing exchange rate means. A row only marks that it has one.
		out.Total = &kernel.Total{Amount: c.Total.Amount}
		if !c.Total.Complete() {
			out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.categories.row.without", i18n.Str("currencies", design.Listed(ctx, c.Total.Missing))), Tone: design.Watch})
		}
	}
	return out
}

// shares are the parts of the bar of a category: what is in it, or only itself.
func shares(c categories.Category) []design.Share {
	if len(c.Parts) == 0 {
		return []design.Share{{Name: c.Name, Percent: c.Percent, Color: c.Color}}
	}
	var out []design.Share
	for _, part := range c.Parts {
		if part.Percent > 0 {
			out = append(out, design.Share{Name: part.Name, Percent: part.Percent, Color: part.Color})
		}
	}
	return out
}

// unknown reports a total of which nothing could be added up, so that it does not read as nothing.
func unknown(total kernel.Total) bool { return !total.Complete() && total.Amount.IsZero() }

// menu is what can be done with a category. now returns it as it is when an entry is chosen.
func (p *page) menu(ctx context.Context, now func() categories.Category) []widgets.MenuEntry {
	entry := func(id string, do func()) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.categories.do." + id), OnSelect: do}
	}
	deleteKey := "delete"
	if now().Used {
		deleteKey = "mergeRemove"
	}
	return []widgets.MenuEntry{
		entry("edit", func() { p.open(panel{verb: editVerb, id: now().ID}) }),
		entry("merge", func() { p.open(panel{verb: mergeVerb, id: now().ID}) }),
		entry("addIn", func() { p.open(panel{verb: openVerb, id: design.OpenNew, partOf: now().ID}) }),
		{ID: "delete", Label: kit.Msg("web.categories.do." + deleteKey), OnSelect: func() { p.remove(ctx, now()) }},
	}
}

// remove deletes a category nothing uses. For one in use it asks which other one takes over.
func (p *page) remove(ctx context.Context, c categories.Category) {
	if c.Used {
		p.open(panel{verb: mergeVerb, id: c.ID})
		return
	}
	movedUp := rx.New("")
	now, _ := p.data.Get(rx.Untracked())
	nextID := nextTitleID(now, p.unfolded(rx.Untracked()), c.ID)
	p.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			removed, err := p.area.Remove(ctx, c.ID, c.Stamp)
			movedUp.Set(design.Listed(ctx, removed.MovedUp))
			return removed.Receipt, err
		},
		Done: kit.Fn(func(t *rx.Track) string {
			if names := movedUp.Get(t); names != "" {
				return i18n.T(ctx, "web.categories.did.deleteUp", design.Named("names", names))
			}
			return i18n.T(ctx, "web.categories.did.delete")
		}),
		Then: func(kernel.Receipt) {
			p.leaveRecord(c.ID)
			p.focusRow(nextID)
		},
	})
}

// leaveRecord closes the drawer of a category that is gone.
func (p *page) leaveRecord(id string) {
	if panelAt(p.rc)(rx.Untracked()).id == id {
		p.close()
	}
}
