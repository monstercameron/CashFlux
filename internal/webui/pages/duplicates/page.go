// SPDX-License-Identifier: MIT

// Package duplicates is the page that finds transactions that were entered twice. page.go holds the
// page and its list, deck.go which entries are shown to decide about and what comes after them.
// compare.go lays these entries side by side, settle.go decides, and words.go is what the page says.
package duplicates

import (
	"context"
	"net/url"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// documentKey is the part of the address that names the import the page is about.
const documentKey = "document"

// The lists of the page. The last one starts folded: its groups are settled.
const (
	likelyList  = "likely"
	unclearList = "unclear"
	keptList    = "kept"
)

// listStep is how many groups a list shows at first, and how many more with each press.
const listStep = 20

// screen is what the parts of the page share.
type screen struct {
	area     duplicates.API
	data     *design.Data[duplicates.Page]
	document rx.Getter[string]
	run      *design.Command
	lists    map[string]*listLook
}

// listLook is how much of a list is shown.
type listLook struct {
	folded *rx.Signal[bool]
	shown  *rx.Signal[int]
}

// Page returns the page on the duplicates area.
func Page(area duplicates.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		s := &screen{area: area, document: rx.At(rc.Query, documentKey), run: design.NewCommand(ctx), lists: map[string]*listLook{}}
		for _, id := range []string{likelyList, unclearList, keptList} {
			s.lists[id] = &listLook{folded: rx.New(id == keptList), shown: rx.New(listStep)}
		}
		s.data = design.ReadBy(ctx, s.document, func(ctx context.Context, id string) (duplicates.Page, error) {
			return area.Page(ctx, duplicates.View{DocumentID: id})
		})
		d := newDeck(ctx, s, rc)
		return design.Page(ctx, design.PageOpts{
			Title:    kit.Msg("web.duplicates.title"),
			ViewOnly: func(t *rx.Track) bool { page, ok := s.data.Get(t); return ok && !page.CanEdit },
			Opening:  s.opening(ctx),
			Step:     d.step,
			Body:     func(ctx context.Context) h.Node { return s.body(ctx, d) },
		})
	}
}

func (s *screen) opening(ctx context.Context) rx.Getter[*design.Opening] {
	return func(t *rx.Track) *design.Opening {
		page, ok := s.data.Get(t)
		if !ok || page.Answer.Case == duplicates.None {
			return nil // the empty page says it, with the same way on
		}
		return &design.Opening{Answer: answer(ctx, page, s.document(t) != ""), Links: s.links(t, page)}
	}
}

func (s *screen) links(t *rx.Track, page duplicates.Page) []widgets.Action {
	document := s.document(t)
	if document == "" {
		return []widgets.Action{{ID: "transactions", Label: kit.Msg("web.duplicates.link.transactions"), Href: "/transactions"}}
	}
	back := widgets.Action{ID: "file", Label: kit.Msg("web.duplicates.link.imports"), Href: "/documents?open=" + url.QueryEscape(document)}
	if page.File != "" {
		back.Label = kit.Msg("web.duplicates.link.file", design.Named("file", page.File))
	}
	links := []widgets.Action{back}
	if page.Others > 0 {
		links = append(links, widgets.Action{ID: "all", Label: kit.Msg("web.duplicates.link.all"), Href: "/duplicates"})
	}
	return links
}

// body is what has to be decided now, and beside it everything there is.
func (s *screen) body(ctx context.Context, d *deck) h.Node {
	return design.Load(ctx, design.LoadOpts[duplicates.Page]{
		Data:      s.data,
		Lines:     8,
		Empty:     func(p duplicates.Page) bool { return p.Answer.Case == duplicates.None },
		EmptyView: s.empty(ctx),
		View: func(_ context.Context, page rx.Getter[duplicates.Page]) h.Node {
			list := func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{
					Label:  kit.Msg("web.duplicates.list"),
					Groups: func(t *rx.Track) []design.Group { return s.groups(ctx, t, page(t), d) },
					OnFold: func(id string, folded bool) { s.lists[id].folded.Set(folded) },
				})
			}
			return h.IfElse(func(t *rx.Track) bool { return d.current(t) != "" },
				func(ctx context.Context) h.Node {
					return design.Beside(ctx, d.card, func(ctx context.Context) h.Node {
						return h.If(d.ready, list)
					})
				}, list)
		},
	})
}

func (s *screen) empty(ctx context.Context) *widgets.EmptyOpts {
	title := func(t *rx.Track) string {
		page, _ := s.data.Get(t)
		if page.File != "" {
			return i18n.T(ctx, "web.duplicates.empty.file", design.Named("file", page.File))
		}
		return i18n.T(ctx, "web.duplicates.empty.title")
	}
	action := widgets.Action{ID: "transactions", Label: kit.Msg("web.duplicates.empty.do"), Href: "/transactions", Variant: kit.Secondary}
	if s.document(rx.Untracked()) != "" {
		action = widgets.Action{ID: "all", Label: kit.Msg("web.duplicates.link.all"), Href: "/duplicates", Variant: kit.Secondary}
	}
	return &widgets.EmptyOpts{Title: kit.Fn(title), Text: kit.Msg("web.duplicates.empty.text"), HeadingLevel: 2, Actions: []widgets.Action{action}}
}

// groups are the ones that wait for a decision, likely ones first, and those that had one.
func (s *screen) groups(ctx context.Context, t *rx.Track, page duplicates.Page, d *deck) []design.Group {
	var out []design.Group
	for _, list := range []struct {
		id     string
		groups []duplicates.Group
	}{{likelyList, page.Likely}, {unclearList, page.Unclear}, {keptList, page.Kept}} {
		if len(list.groups) == 0 {
			continue
		}
		look := s.lists[list.id]
		group := design.Group{ID: list.id, Title: i18n.T(ctx, "web.duplicates.group."+list.id), Count: len(list.groups), Folded: look.folded.Get(t)}
		shown := min(look.shown.Get(t), len(list.groups))
		for _, g := range list.groups[:shown] {
			row := s.row(ctx, page, g, isOf(g, d.current(t)))
			if list.id == keptList && page.CanEdit {
				row.Actions = []widgets.Action{{ID: "ask", Label: kit.Msg("web.duplicates.do.ask"), Variant: kit.Ghost, Busy: s.run.IsBusy, OnClick: func() { d.askAgain(g) }}}
				row.ActionLabels = []kit.Text{kit.Msg("web.duplicates.do.askLabel", design.Named("name", nameOf(ctx, g)))}
			}
			group.Rows = append(group.Rows, row)
		}
		if rest := len(list.groups) - shown; rest > 0 {
			group.More = &widgets.Action{ID: "more-" + list.id, Label: kit.Msg("web.duplicates.more", design.Count("count", min(rest, listStep)), i18n.Int("rest", rest)),
				Variant: kit.Ghost, OnClick: func() { look.shown.Set(look.shown.Peek() + listStep) }}
		}
		out = append(out, group)
	}
	return out
}

// row is one group. The one that is shown beside the list says so.
func (s *screen) row(ctx context.Context, page duplicates.Page, g duplicates.Group, open bool) design.Row {
	row := design.Row{
		ID: g.ID, Title: nameOf(ctx, g), Href: "?" + design.OpenKey + "=" + url.QueryEscape(g.ID), Total: &kernel.Total{Amount: g.Amount}, Signed: g.To == "",
	}
	if open {
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.duplicates.open")})
	}
	row.Facts = append(row.Facts, design.Fact{Text: days(ctx, g, page.Today)})
	if len(g.Entries) > 2 {
		row.Facts = append(row.Facts, design.Fact{Text: design.Plural(ctx, "web.duplicates.entries", len(g.Entries))})
	}
	if g.To == "" {
		row.Facts = append(row.Facts, design.Fact{Text: g.Account})
		switch {
		case g.Amount.IsPositive():
			row.Tone = design.Good
		case g.Amount.IsNegative():
			row.Tone = design.Bad
		}
	}
	return row
}

// isOf reports whether an entry is in a group.
func isOf(g duplicates.Group, id string) bool {
	return slices.ContainsFunc(g.Entries, func(e duplicates.Entry) bool { return e.TransactionID == id })
}
