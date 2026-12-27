// SPDX-License-Identifier: MIT

package studio

import (
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address besides the shared ones.
const (
	viewKey   = "view"
	editKey   = "edit"
	fromKey   = "from"
	figureKey = "figure"
	placeKey  = "on"
	kindKey   = "kind"
	asKey     = "as"
)

// The views. The first one is not in the address.
const (
	tilesView     = "tiles"
	figuresView   = "figures"
	workflowsView = "workflows"
	pagesView     = "pages"
)

// address is what the address asks for: a view, and in it a record, a form or a tile being made.
type address struct {
	view string
	// open is a record or "new", and edit the record whose form is open.
	open, edit string
	// from, figure and place are what a new record starts with.
	from, figure, place string
	// search and kind are what the tiles or the figures were looked through for, so that it is still
	// there when a drawer closes.
	search, kind string
	// as is "steps" to change a figure, a list or a chart step by step.
	as string
}

func at(rc *router.Context) rx.Getter[address] {
	return func(t *rx.Track) address { return read(func(word string) string { return rc.Query(t, word) }) }
}

func read(word func(string) string) address {
	out := address{view: word(viewKey), open: word(design.OpenKey), edit: word(editKey), from: word(fromKey), figure: word(figureKey), place: word(placeKey), search: word(design.SearchKey), kind: word(kindKey), as: word(asKey)}
	switch out.view {
	case tilesView, figuresView, workflowsView, pagesView:
	default:
		out.view = tilesView
	}
	return out
}

// making reports that a tile is being made or changed, which takes the whole page.
func (a address) making() bool { return a.view == tilesView && a.edit != "" }

// drawer names what stands beside the page, for the drawer, which only knows words.
func (a address) drawer() string {
	if a.making() || a.open == "" && a.edit == "" || a.open == "filters" { // the filters have a drawer of their own
		return ""
	}
	a.search, a.kind = "", "" // they are about the list
	return a.words().Encode()
}

func (a address) words() url.Values {
	out := url.Values{}
	for word, value := range map[string]string{
		viewKey: a.view, design.OpenKey: a.open, editKey: a.edit, fromKey: a.from, figureKey: a.figure, placeKey: a.place, design.SearchKey: a.search, kindKey: a.kind, asKey: a.as,
	} {
		if value != "" && (word != viewKey || value != tilesView) {
			out.Set(word, value)
		}
	}
	return out
}

// href leads to the address from anywhere on the page. It replaces all of its words.
func (a address) href() string {
	return strings.TrimSuffix("/studio?"+a.words().Encode(), "?")
}

// addressOf reads the name of a drawer back.
func addressOf(name string) address {
	words, _ := url.ParseQuery(name)
	return read(words.Get)
}

func newTile(from string) address  { return address{edit: design.OpenNew, from: from} }
func changeTile(id string) address { return address{edit: id} }
func newFlow(from string) address {
	return address{view: workflowsView, open: design.OpenNew, from: from}
}
func showFlow(id string) address     { return address{view: workflowsView, open: id} }
func showFigure(name string) address { return address{view: figuresView, open: name} }

// go follows an address without moving the page.
func (p *page) goTo(to address) { p.rc.Navigate(to.href(), router.WithScroll(false)) }

// close leaves the drawer or the maker and stays in the view.
func (p *page) close() {
	now := p.at(rx.Untracked())
	if now.making() {
		now = p.looked.Peek()
	}
	p.rc.Navigate(address{view: now.view, search: now.search, kind: now.kind}.href(), router.WithReplace(), router.WithScroll(false))
}
