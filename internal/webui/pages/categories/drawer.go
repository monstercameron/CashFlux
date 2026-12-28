// SPDX-License-Identifier: MIT

package categories

import (
	"context"
	"errors"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// record is what the open drawer shows, with the panel it was loaded for. A panel fills in only what
// it needs.
type record struct {
	panel   panel
	details categories.Details
	form    categories.Form
	// choices are all categories for a merge, and otherwise those nothing uses.
	choices []categories.Choice
	// edits says that this person may change the categories.
	edits bool
	// err says why there is nothing to show.
	err error
}

func (p *page) record(ctx context.Context, at panel) (record, error) {
	out := record{panel: at}
	ask := func(purpose categories.Purpose) {
		out.choices, out.err = p.area.Choices(ctx, categories.Ask{For: purpose})
	}
	switch {
	case !at.open():
	case at.verb == editVerb:
		out.form, out.err = p.area.Form(ctx, at.id, "")
	case at.verb == openVerb && at.id == design.OpenNew:
		out.form, out.err = p.area.Form(ctx, "", at.partOf)
	case at.verb == openVerb && at.id == unusedID:
		out.choices, out.err = p.area.Choices(ctx, categories.Ask{For: categories.Unused})
	case at.verb == openVerb && at.id == iconsID:
	case at.verb == openVerb && at.id == mergeID:
		ask(categories.From)
	case at.verb == mergeVerb:
		if out.details, out.err = p.area.Category(ctx, at.id); out.err == nil {
			ask(categories.From)
		}
	default:
		out.details, out.err = p.area.Category(ctx, at.id)
	}
	return out, nil
}

// follow returns what the drawer shows, as it changes. The drawer slides out after its panel has
// left the address, and keeps what it showed until then.
func (p *page) follow(ctx context.Context) rx.Getter[record] {
	at := p.opened.Peek().panel
	return p.opened.Follow(ctx, func(r record) bool { return r.panel == at && r.err == nil })
}

// drawer shows a category or a form. When one follows another, the first stays until the second has
// loaded.
func (p *page) drawer(ctx context.Context) h.Node {
	at := panelAt(p.rc)
	return design.Drawer(ctx, design.DrawerOpts{
		Key: func(t *rx.Track) string {
			if !at(t).open() {
				return ""
			}
			loaded, _ := p.opened.Get(t)
			return loaded.panel.key()
		},
		Ready: p.data.Ready, // it knows who may edit
		Close: p.close,
		Title: func(key string) kit.Text { return p.drawerTitle(ctx, panelOf(key)) },
		Body: func(ctx context.Context, key string, _ func()) h.Node {
			opened := p.opened.Follow(ctx, func(r record) bool { return r.panel.key() == key })
			now := func(t *rx.Track) record {
				out := opened(t)
				out.edits = p.canEdit(t)
				return out
			}
			return design.Anew(ctx, now, alike, p.shown)
		},
	})
}

// alike reports two answers for which a drawer that is open is not drawn again: what is read keeps up by itself.
func alike(a, b record) bool {
	at := a.panel
	reads := at.verb == openVerb && at.id != design.OpenNew && at.id != mergeID && at.id != unusedID
	return design.StillThere(a.err, b.err) && a.edits == b.edits && (reads || design.Same(a, b))
}

func (p *page) shown(ctx context.Context, open record) h.Node {
	at := open.panel
	switch {
	case errors.Is(open.err, kernel.ErrNotFound):
		return design.Gone(ctx, p.close)
	case open.err != nil:
		return p.failed(ctx, open.err, p.opened.Reload)
	case at.changes() && !open.edits:
		return design.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx)})
	case at.verb == mergeVerb:
		return p.merging(ctx, open)
	case at.verb == editVerb:
		return p.editing(ctx, open.form)
	case at.id == design.OpenNew:
		return p.adding(ctx, open.form)
	case at.id == mergeID:
		return p.merging(ctx, open)
	case at.id == unusedID:
		return p.clearing(ctx, open.choices)
	case at.id == iconsID:
		return p.iconsDrawer(ctx)
	}
	return p.category(ctx)
}

// titles are the headings of the drawers that are not about one category.
var titles = map[string]string{design.OpenNew: "form.add", mergeID: "more.merge", unusedID: "more.unused", iconsID: "icons.title"}

func (p *page) drawerTitle(ctx context.Context, at panel) kit.Text {
	if at.verb == openVerb && titles[at.id] != "" {
		return kit.Msg("web.categories." + titles[at.id])
	}
	return kit.Fn(func(t *rx.Track) string {
		loaded, _ := p.opened.Get(t)
		name := loaded.details.Name
		if at.verb == editVerb {
			name = loaded.form.Draft.Name
		}
		switch {
		case loaded.panel != at || name == "":
			return kit.Msg("web.categories.one").Getter(ctx)(t)
		case at.verb == openVerb:
			return name
		}
		return kit.Msg("web.categories."+at.verb+".title", nameArg(name)).Getter(ctx)(t)
	})
}

func (p *page) failed(ctx context.Context, err error, retry func()) h.Node {
	o := widgets.AlertOpts{Tone: widgets.ToneDanger, Live: true, Title: kit.Msg("web.load.failed"), Text: kit.Lit(design.Use(ctx).Problem(err))}
	if retry != nil {
		o.Actions = []widgets.Action{{ID: "retry", Label: kit.Msg("web.load.retry"), Variant: kit.Secondary, OnClick: retry}}
	}
	return design.Notice(ctx, o)
}
