// SPDX-License-Identifier: MIT

// Package duplicates is the page that finds transactions that were entered twice. page.go holds the
// list, compare.go and settle.go the drawer in which one group is decided, words.go what the page
// says about it.
package duplicates

import (
	"context"
	"net/url"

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

// screen is what the parts of the page share.
type screen struct {
	area     duplicates.API
	data     *design.Data[duplicates.Page]
	document rx.Getter[string]
	run      *design.Command
	// folded says which lists show only their heading.
	folded map[string]*rx.Signal[bool]
}

// Page returns the page on the duplicates area.
func Page(area duplicates.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		s := &screen{
			area: area, document: rx.At(rc.Query, documentKey), run: design.NewCommand(ctx),
			folded: map[string]*rx.Signal[bool]{likelyList: rx.New(false), unclearList: rx.New(false), keptList: rx.New(true)},
		}
		s.data = design.ReadBy(ctx, s.document, func(ctx context.Context, id string) (duplicates.Page, error) {
			return area.Page(ctx, duplicates.View{DocumentID: id})
		})
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Title:    kit.Msg("web.duplicates.title"),
				ViewOnly: func(t *rx.Track) bool { page, ok := s.data.Get(t); return ok && !page.CanEdit },
				Opening:  s.opening(ctx),
				Body:     s.body,
			}),
			s.drawer(ctx, rc),
		)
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
		back.Label = kit.Msg("web.duplicates.link.file", i18n.Str("file", page.File))
	}
	links := []widgets.Action{back}
	if page.Others > 0 {
		links = append(links, widgets.Action{ID: "all", Label: kit.Msg("web.duplicates.link.all"), Href: "/duplicates"})
	}
	return links
}

func (s *screen) body(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[duplicates.Page]{
		Data:      s.data,
		Lines:     3,
		Empty:     func(p duplicates.Page) bool { return p.Answer.Case == duplicates.None },
		EmptyView: s.empty(ctx),
		View: func(ctx context.Context, page rx.Getter[duplicates.Page]) h.Node {
			return design.Rows(ctx, design.RowsOpts{
				Label:  kit.Msg("web.duplicates.list"),
				Groups: func(t *rx.Track) []design.Group { return s.lists(ctx, t, page(t)) },
				OnFold: func(id string, folded bool) { s.folded[id].Set(folded) },
			})
		},
	})
}

func (s *screen) empty(ctx context.Context) *widgets.EmptyOpts {
	title := func(t *rx.Track) string {
		page, _ := s.data.Get(t)
		if page.File != "" {
			return i18n.T(ctx, "web.duplicates.empty.file", i18n.Str("file", page.File))
		}
		return i18n.T(ctx, "web.duplicates.empty.title")
	}
	action := widgets.Action{ID: "transactions", Label: kit.Msg("web.duplicates.empty.do"), Href: "/transactions", Variant: kit.Secondary}
	if s.document(rx.Untracked()) != "" {
		action = widgets.Action{ID: "all", Label: kit.Msg("web.duplicates.link.all"), Href: "/duplicates", Variant: kit.Secondary}
	}
	return &widgets.EmptyOpts{Title: kit.Fn(title), Text: kit.Msg("web.duplicates.empty.text"), HeadingLevel: 2, Actions: []widgets.Action{action}}
}

// lists are the groups that wait for a decision, likely ones first, and those that had one.
func (s *screen) lists(ctx context.Context, t *rx.Track, page duplicates.Page) []design.Group {
	var out []design.Group
	for _, list := range []struct {
		id     string
		groups []duplicates.Group
	}{{likelyList, page.Likely}, {unclearList, page.Unclear}, {keptList, page.Kept}} {
		if len(list.groups) == 0 {
			continue
		}
		group := design.Group{ID: list.id, Title: i18n.T(ctx, "web.duplicates.group."+list.id), Count: len(list.groups), Folded: s.folded[list.id].Get(t)}
		for _, g := range list.groups {
			group.Rows = append(group.Rows, s.row(ctx, page, g, list.id == keptList))
		}
		out = append(out, group)
	}
	return out
}

func (s *screen) row(ctx context.Context, page duplicates.Page, g duplicates.Group, kept bool) design.Row {
	href := "?" + design.OpenKey + "=" + url.QueryEscape(g.ID)
	row := design.Row{
		ID: g.ID, Title: nameOf(ctx, g), Href: href, Total: &kernel.Total{Amount: g.Amount}, Signed: g.To == "", Note: reason(ctx, g, page.Today).String(ctx),
		Facts: []design.Fact{{Text: i18n.Plural(ctx, "web.duplicates.entries", float64(len(g.Entries)), i18n.Int("count", len(g.Entries)))}, {Text: days(ctx, g, page.Today)}},
	}
	if g.To == "" {
		row.Facts = append(row.Facts, design.Fact{Text: g.Account})
		if g.Amount.IsPositive() {
			row.Tone = design.Good
		}
	}
	switch {
	case !page.CanEdit:
	case kept:
		row.Actions = []widgets.Action{{ID: "ask", Label: kit.Msg("web.duplicates.do.ask"), Variant: kit.Ghost, Busy: s.run.IsBusy, OnClick: func() { s.askAgain(g, nil) }}}
	default:
		row.Actions = []widgets.Action{
			{ID: "compare", Label: kit.Msg("web.duplicates.do.compare"), Variant: kit.Outline, Href: href},
			{ID: "keep", Label: keepLabel(g), Variant: kit.Ghost, Busy: s.run.IsBusy, OnClick: func() { s.keep(g, nil, nil) }},
		}
	}
	return row
}

func keepLabel(g duplicates.Group) kit.Text {
	if len(g.Entries) == 2 {
		return kit.Msg("web.duplicates.do.keep")
	}
	return kit.Msg("web.duplicates.do.keepAll", i18n.Int("count", len(g.Entries)))
}

// keep says that the entries of a group are different payments. done and conflict may be nil.
func (s *screen) keep(g duplicates.Group, done, conflict func()) {
	s.run.Run(design.RunOpts{
		Do:       func(ctx context.Context) (kernel.Receipt, error) { return s.area.KeepApart(ctx, g.Entries) },
		Done:     kit.Msg("web.duplicates.did.keep"),
		Then:     s.then(done),
		Conflict: conflict,
	})
}

func (s *screen) askAgain(g duplicates.Group, done func()) {
	s.run.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return s.area.AskAgain(ctx, g.ID) },
		Done: kit.Msg("web.duplicates.did.ask"),
		Then: s.then(done),
	})
}

// then reads the list again. A commit does that by itself, but made-up records have none.
func (s *screen) then(done func()) func(kernel.Receipt) {
	return func(receipt kernel.Receipt) {
		if done != nil {
			done()
		}
		if !receipt.Changed() {
			s.data.Reload()
		}
	}
}
