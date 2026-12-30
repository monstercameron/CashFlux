// SPDX-License-Identifier: MIT

// Package investments is the page that says how the investments are doing. page.go holds the page,
// look.go what its address asks for, answer.go what it says first, history.go, held.go and mix.go the
// evidence, drawer.go what opens over it, and copy.go the wording.
package investments

import (
	"context"
	"errors"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// page is the page while it is open.
type page struct {
	area   investments.API
	rc     *router.Context
	data   *design.Data[sheet]
	opened *design.Data[record]
	do     *design.Command
	phone  rx.Getter[bool]
	narrow rx.Getter[bool] // one column
	words  context.Context // of the page, because a query has none of its own
}

// sheet is what the kernel returned. The account, group or member of an old link can be gone.
type sheet struct {
	investments.Page
	gone bool
}

// Page returns the page on the investments area.
func Page(area investments.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &page{area: area, rc: rc, do: design.NewCommand(ctx), phone: observers.MatchMedia(ctx, ds.BelowMD), narrow: observers.MatchMedia(ctx, ds.BelowLG), words: ctx}
		p.data = design.ReadBy(ctx, viewAt(rc), p.read)
		p.opened = design.ReadBy(ctx, panelAt(rc), p.record)
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Title:    kit.Msg("web.investments.title"),
				Scope:    p.scope,
				Main:     p.mainAction(ctx),
				MainWhen: p.canEdit,
				MoreFn:   p.more,
				ViewOnly: func(t *rx.Track) bool { s, ok := p.data.Get(t); return ok && !s.CanEdit },
				Opening:  func(t *rx.Track) *design.Opening { s, ok := p.data.Get(t); return opening(ctx, s, ok) },
				Body: func(ctx context.Context) h.Node {
					return design.Load(ctx, design.LoadOpts[sheet]{Data: p.data, Lines: 9, View: p.body})
				},
			}),
			p.drawer(ctx),
		)
	}
}

func (p *page) read(ctx context.Context, view investments.View) (sheet, error) {
	view.Adjustment = i18n.T(p.words, "web.investments.adjustment")
	out, err := p.area.Page(ctx, view)
	if errors.Is(err, kernel.ErrNotFound) {
		return sheet{gone: true}, nil
	}
	return sheet{Page: out}, err
}

// more are the things people do here once in a while. On a phone it also has the filter, which would
// take a line of its own there.
func (p *page) more(t *rx.Track) []widgets.MenuEntry {
	var out []widgets.MenuEntry
	if s, _ := p.data.Get(t); p.phone(t) && len(scopeOptions(s.Scopes)) > 2 {
		out = append(out, widgets.MenuEntry{ID: "show", Label: kit.Msg("web.investments.show.which"), Children: p.scopeEntries(scopeOptions(s.Scopes))})
	}
	if !p.canEdit(t) {
		return out
	}
	for _, word := range []string{design.OpenNew, importWord, indexWord, targetsWord} {
		out = append(out, widgets.MenuEntry{ID: word, Label: kit.Msg("web.investments." + titles[word]), OnSelect: func() { p.open(panel{verb: design.OpenKey, id: word}) }})
	}
	return out
}

// canEdit reports that there is an account, and that this person may change what is in it.
func (p *page) canEdit(t *rx.Track) bool {
	s, _ := p.data.Get(t)
	return s.CanEdit && !s.Empty && !s.gone
}

// mainAction brings the prices up to date, or adds the first holding while there is nothing to price.
func (p *page) mainAction(ctx context.Context) *widgets.Action {
	word := func(t *rx.Track) string {
		if s, _ := p.data.Get(t); s.Opening.Prices == 0 {
			return design.OpenNew
		}
		return pricesWord
	}
	return &widgets.Action{
		ID: "main", Label: kit.Fn(func(t *rx.Track) string { return i18n.T(ctx, "web.investments."+titles[word(t)]) }),
		OnClick: func() { p.open(panel{verb: design.OpenKey, id: word(rx.Untracked())}) },
	}
}

// contents says which parts there are to draw.
type contents struct{ gone, empty, canEdit, counted, held, fees, sold bool }

// body is the evidence. Without an account there is none, and the answer says why.
func (p *page) body(ctx context.Context, data rx.Getter[sheet]) h.Node {
	return h.Key(func(t *rx.Track) contents {
		s := data(t)
		return contents{gone: s.gone, empty: s.Empty, canEdit: s.CanEdit, counted: s.Opening.Way != investments.NoneOwned && s.Opening.Way != investments.NoneCounted && s.Opening.Way != investments.NoRates,
			held: len(s.Mix.By) > 0, fees: len(s.Mix.By) > 0 || len(s.Fees.Unpriced) > 0, sold: len(s.Sales) > 0}
	}, func(ctx context.Context, c contents) h.Node {
		switch {
		case c.gone:
			return p.nothingThere(ctx)
		case c.empty:
			return nothingYet(ctx, c.canEdit)
		}
		return p.columns(ctx, data, c)
	})
}

// columns puts holdings right after portfolio value, followed by allocation mix, breakdown, fees,
// and realized sales.
func (p *page) columns(ctx context.Context, data rx.Getter[sheet], c contents) h.Node {
	var value, mix, quiet []func(context.Context) h.Node
	if c.counted {
		value = append(value, func(ctx context.Context) h.Node { return p.history(ctx, data) })
		quiet = append(quiet, func(ctx context.Context) h.Node { return p.sum(ctx, data) })
	}
	if c.counted && c.held {
		mix = append(mix, func(ctx context.Context) h.Node { return p.mix(ctx, data, c.canEdit) })
	}
	if c.fees {
		quiet = append(quiet, func(ctx context.Context) h.Node { return p.fees(ctx, data) })
	}
	if c.sold {
		quiet = append(quiet, func(ctx context.Context) h.Node { return p.sold(ctx, data) })
	}
	held := func(wide bool) []func(context.Context) h.Node {
		return []func(context.Context) h.Node{func(ctx context.Context) h.Node { return p.held(ctx, data, wide) }}
	}
	return h.IfElse(p.narrow, func(ctx context.Context) h.Node {
		return design.Stacked(ctx, slices.Concat(value, held(false), mix, quiet)...)
	}, func(ctx context.Context) h.Node {
		head := slices.Concat(value, held(true))
		if len(mix) == 0 || len(quiet) == 0 {
			return design.Stacked(ctx, slices.Concat(head, mix, quiet)...)
		}
		tail := func(ctx context.Context) h.Node {
			return design.Beside(ctx, column(mix), column(quiet))
		}
		return design.Stacked(ctx, append(head, tail)...)
	})
}

func column(parts []func(context.Context) h.Node) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		items := make([]h.Item, len(parts))
		for i, part := range parts {
			items[i] = part(ctx)
		}
		return h.Fragment(items...)
	}
}

func nothingYet(ctx context.Context, canEdit bool) h.Node {
	o := widgets.EmptyOpts{Title: kit.Msg("web.investments.empty.title"), Text: kit.Msg("web.investments.empty.text"), HeadingLevel: 2}
	if canEdit {
		o.Actions = []widgets.Action{addAccount()}
	}
	return design.EmptyState(ctx, o)
}

// needsAccount stands in the drawer instead of a form that nobody could save: a holding belongs to an
// account, and there is none to choose.
func needsAccount(ctx context.Context) h.Node {
	return design.EmptyState(ctx, widgets.EmptyOpts{
		Title: kit.Msg("web.investments.account.title"), Text: kit.Msg("web.investments.empty.text"), Compact: true, HeadingLevel: 3,
		Actions: []widgets.Action{addAccount()},
	})
}

func addAccount() widgets.Action {
	return widgets.Action{ID: "add", Label: kit.Msg("web.investments.empty.add"), Href: "/accounts?open=" + design.OpenNew + "&kind=investment"}
}

// nothingThere is for a link to an account, group or person that is gone.
func (p *page) nothingThere(ctx context.Context) h.Node {
	return design.EmptyState(ctx, widgets.EmptyOpts{
		Title: kit.Msg("web.gone.title"), Text: kit.Msg("web.gone.text"), HeadingLevel: 2,
		Actions: []widgets.Action{{ID: "everything", Label: kit.Msg("web.investments.show.everything"), OnClick: func() { p.choose("") }}},
	})
}
