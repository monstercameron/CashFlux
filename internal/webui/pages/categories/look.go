// SPDX-License-Identifier: MIT

package categories

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address that open a drawer.
const (
	openVerb  = design.OpenKey
	editVerb  = "edit"
	mergeVerb = "merge"
)

// The drawers that are not about one category.
const (
	mergeID  = "merge"
	unusedID = "unused"
)

// The words that say more about a drawer: what a new category is part of, and which one takes over.
const (
	categoryKey = "category"
	intoKey     = "into"
)

const dayWord = time.DateOnly

// panel says which drawer is open and for what.
type panel struct {
	verb, id string
	// partOf is the category a new one starts in, and into the one that takes over in a merge.
	partOf, into string
}

func (p panel) open() bool { return p != panel{} }

// changes reports a drawer only somebody who may edit has a use for.
func (p panel) changes() bool {
	return p.verb != openVerb || p.id == design.OpenNew || p.id == mergeID || p.id == unusedID
}

func (p panel) words() url.Values {
	out := url.Values{}
	for key, value := range map[string]string{p.verb: p.id, categoryKey: p.partOf, intoKey: p.into} {
		if value != "" {
			out.Set(key, value)
		}
	}
	return out
}

func (p panel) href() string { return "?" + p.words().Encode() }

// key names the panel for the drawer, which only knows words.
func (p panel) key() string {
	if !p.open() {
		return ""
	}
	return p.words().Encode()
}

func panelAt(rc *router.Context) rx.Getter[panel] {
	return func(t *rx.Track) panel {
		return panelIn(func(word string) string { return rc.Query(t, word) })
	}
}

// panelOf reads a panel's key back.
func panelOf(key string) panel {
	words, _ := url.ParseQuery(key)
	return panelIn(words.Get)
}

func panelIn(word func(string) string) panel {
	for _, verb := range []string{mergeVerb, editVerb, openVerb} {
		id := word(verb)
		if id == "" {
			continue
		}
		out := panel{verb: verb, id: id}
		switch {
		case verb == mergeVerb:
			out.into = word(intoKey)
		case verb == openVerb && id == design.OpenNew:
			out.partOf = word(categoryKey)
		}
		return out
	}
	return panel{}
}

// open shows a drawer in place of the one that is open.
func (p *page) open(at panel) { p.leave(at.words()) }

func (p *page) close() { p.leave(nil) }

// leave takes the words of the present drawer out of the address and puts others in.
func (p *page) leave(words url.Values) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for _, key := range []string{openVerb, editVerb, mergeVerb, categoryKey, intoKey} {
		query.Del(key)
	}
	for key, values := range words {
		query[key] = values
	}
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithScroll(false))
}

// pageOf is the address of another page with words and their values.
func pageOf(path string, words ...string) string {
	query := url.Values{}
	for i := 0; i+1 < len(words); i += 2 {
		query.Set(words[i], words[i+1])
	}
	return path + "?" + query.Encode()
}

// listed joins names the way they are said: "Fuel, Parking and Repairs".
func listed(ctx context.Context, names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	last := len(names) - 1
	return i18n.T(ctx, "web.categories.parts.two", i18n.Str("first", strings.Join(names[:last], ", ")), i18n.Str("second", names[last]))
}

// placed names a category together with the one it is in, because two may have the same name.
func placed(ctx context.Context, choice categories.Choice) string {
	if len(choice.Path) == 0 {
		return choice.Name
	}
	return i18n.T(ctx, "web.categories.parts.in", i18n.Str("name", choice.Name), i18n.Str("parent", strings.Join(choice.Path, ", ")))
}
