// SPDX-License-Identifier: MIT

package categories

import (
	"context"
	"maps"
	"net/url"
	"slices"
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
	iconsID  = "icons"
)

// The words that say more about a drawer: what a new category is part of, and which one takes over.
const (
	categoryKey = "category"
	intoKey     = "into"
)

// The words that say how the lists are shown: their order, and which categories show what is in them.
const (
	byKey       = "by"
	unfoldedKey = "in"
)

const dayWord = time.DateOnly

// viewAt is what the kernel is asked for. An order nobody knows counts as the usual one.
func viewAt(rc *router.Context) rx.Getter[categories.View] {
	return func(t *rx.Track) categories.View {
		out := categories.View{Search: rc.Query(t, design.SearchKey)}
		if rc.Query(t, byKey) == string(categories.ByName) {
			out.By = categories.ByName
		}
		return out
	}
}

// unfoldedParam extracts a canonical key for the "in" query parameter alone so unrelated
// query changes (opening/closing a drawer via ?open=, ?edit=, ?merge=) do not re-render lists.
func unfoldedParam(rawQuery string) string {
	words, _ := url.ParseQuery(rawQuery)
	if len(words[unfoldedKey]) == 0 {
		return ""
	}
	return strings.Join(words[unfoldedKey], "\x00")
}

// unfolded are the ids of the categories that show what is in them.
func (p *page) unfolded(t *rx.Track) []string {
	raw := p.unfoldAt.Get(t)
	if raw == "" {
		return nil
	}
	return strings.Split(raw, "\x00")
}

// fold opens or closes the list of what is in a category.
func (p *page) fold(id string, folded bool) {
	p.rewrite(func(words url.Values) {
		words[unfoldedKey] = slices.DeleteFunc(words[unfoldedKey], func(open string) bool { return open == id })
		if !folded {
			words.Add(unfoldedKey, id)
		}
	})
}

// panel says which drawer is open and for what.
type panel struct {
	verb, id string
	// partOf is the category a new one starts in, and into the one that takes over in a merge.
	partOf, into string
}

func (p panel) open() bool { return p != panel{} }

// changes reports a drawer only somebody who may edit has a use for.
func (p panel) changes() bool {
	return p.verb != openVerb || p.id == design.OpenNew || p.id == mergeID || p.id == unusedID || p.id == iconsID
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

// drawerKind says whether an address has a category drawer open to read, a form, or none.
func drawerKind(words url.Values) design.DrawerKind {
	switch at := panelIn(words.Get); {
	case !at.open():
		return design.NoDrawer
	case at.verb == openVerb && !at.changes():
		return design.ReadingDrawer
	}
	return design.FormDrawer
}

// open shows a drawer in place of the one that is open.
func (p *page) open(at panel) { p.leave(at.words()) }

// back leaves a form for the drawer or page it was opened from, or closes it.
func (p *page) back() {
	if p.wayBack == nil || !p.wayBack.Go() {
		p.close()
	}
}

func (p *page) close() {
	design.CloseDrawer(p.rc, openVerb, editVerb, mergeVerb, categoryKey, intoKey)
}

// leaveAndUnfold closes the drawer and opens any parent categories needed to show a row.
func (p *page) leaveAndUnfold(ids []string) {
	if len(ids) == 0 {
		p.close()
		return
	}
	p.rewrite(func(query url.Values) {
		for _, key := range []string{openVerb, editVerb, mergeVerb, categoryKey, intoKey} {
			query.Del(key)
		}
		for _, id := range ids {
			if id != "" && !slices.Contains(query[unfoldedKey], id) {
				query.Add(unfoldedKey, id)
			}
		}
	})
}

func (p *page) focusRow(id string) {
	if id != "" {
		p.focusSearch.Set(strings.TrimSpace(viewAt(p.rc)(rx.Untracked()).Search))
		p.focusID.Set(id)
	}
}

func (p *page) watchFocus(ctx context.Context) {
	rx.WatchSync(ctx, func(t *rx.Track) {
		target := p.focusID.Get(t)
		if target == "" || panelAt(p.rc)(t).open() {
			return
		}
		if strings.TrimSpace(viewAt(p.rc)(t).Search) != p.focusSearch.Peek() {
			p.focusID.Set("")
			return
		}
		if _, ok := p.data.Get(t); !ok {
			return
		}
		rx.AfterCommit(ctx, func() {
			if p.focusID.Peek() != target || p.listRef == nil {
				return
			}
			for _, el := range p.listRef.FindAll(`[data-control="title"]`) {
				if row := el.Closest("[data-row]"); row != nil && row.Data("row") == target {
					el.Focus()
					p.focusID.Set("")
					return
				}
			}
		})
	})
}

// ancestorsOf returns the ids of every category enclosing id, outermost first.
func ancestorsOf(page categories.Page, id string) []string {
	var find func(list []categories.Category, path []string) []string
	find = func(list []categories.Category, path []string) []string {
		for _, c := range list {
			if c.ID == id {
				return path
			}
			if found := find(c.In, append(slices.Clone(path), c.ID)); found != nil {
				return found
			}
		}
		return nil
	}
	if found := find(page.Spending.Categories, nil); found != nil {
		return found
	}
	return find(page.Income.Categories, nil)
}

// nextTitleID returns the id of the row title after id in the visible list, or before it when id is last.
func nextTitleID(page categories.Page, unfolded []string, id string) string {
	var visible []string
	var walk func(list []categories.Category)
	walk = func(list []categories.Category) {
		for _, c := range list {
			visible = append(visible, c.ID)
			if len(c.In) > 0 && slices.Contains(unfolded, c.ID) {
				walk(c.In)
			}
		}
	}
	walk(page.Spending.Categories)
	walk(page.Income.Categories)
	i := slices.Index(visible, id)
	switch {
	case i < 0 || len(visible) < 2:
		return ""
	case i+1 < len(visible):
		return visible[i+1]
	default:
		return visible[i-1]
	}
}

// leave takes the words of the present drawer out of the address and puts others in.
func (p *page) leave(words url.Values) {
	p.rewrite(func(query url.Values) {
		for _, key := range []string{openVerb, editVerb, mergeVerb, categoryKey, intoKey} {
			query.Del(key)
		}
		maps.Copy(query, words)
	})
}

// rewrite changes words of the address and leaves the others.
func (p *page) rewrite(change func(url.Values)) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	change(query)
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

// placed names a category together with the one it is in, because two may have the same name.
func placed(ctx context.Context, choice categories.Choice) string {
	if len(choice.Path) == 0 {
		return choice.Name
	}
	return i18n.T(ctx, "web.categories.parts.in", design.Named("name", choice.Name), design.Named("parent", strings.Join(choice.Path, i18n.T(ctx, "web.categories.sep"))))
}
