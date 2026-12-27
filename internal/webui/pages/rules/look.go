// SPDX-License-Identifier: MIT

package rules

import (
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address besides the shared ones.
const (
	viewKey        = "view"
	namesView      = "names"
	categoryKey    = "category"
	transactionKey = "transaction"
	textKey        = "text"
)

// The verbs of the address that open a drawer. One is open at a time.
const (
	openVerb  = design.OpenKey
	editVerb  = "edit"
	applyVerb = "apply"
)

// The words of ?open= that are not the id of a rule.
const (
	orderID = "order"
	pastID  = "past"
)

// look is what the address asks the page to list.
type look struct {
	names bool
	rules.View
}

func (l look) filtered() bool { return l.View != rules.View{} }

func lookAt(rc *router.Context) rx.Getter[look] {
	return func(t *rx.Track) look {
		out := look{names: rc.Query(t, viewKey) == namesView}
		out.Search = rc.Query(t, design.SearchKey)
		// A link that fills in a new rule names its category, and not a filter.
		if !out.names {
			if cat := rc.Query(t, categoryKey); cat != "" && !panelAt(rc)(t).filledIn() {
				out.CategoryID = cat
			}
		}
		return out
	}
}

// panel says which drawer is open and for what.
type panel struct {
	names    bool
	verb, id string
	// seed is what a link fills into the form for a new rule or name.
	seed rules.Seed
}

func (p panel) open() bool { return p.id != "" }

// adds reports that the drawer is the form for a new rule or name.
func (p panel) adds() bool { return p.verb == openVerb && p.id == design.OpenNew }

func (p panel) filledIn() bool { return p.seed.Text != "" || p.seed.TransactionID != "" }

// words are the panel in the address.
func (p panel) words() url.Values {
	out := url.Values{}
	for key, value := range map[string]string{
		p.verb: p.id, textKey: p.seed.Text, transactionKey: p.seed.TransactionID, categoryKey: p.seed.CategoryID,
	} {
		if key != "" && value != "" {
			out.Set(key, value)
		}
	}
	return out
}

func (p panel) changes() bool {
	return p.names || p.adds() || p.verb == editVerb || p.verb == applyVerb || p.id == pastID || p.id == orderID
}

func (p panel) allWords() url.Values {
	words := p.words()
	if p.names {
		words.Set(viewKey, namesView)
	}
	return words
}

func (p panel) href() string { return "?" + p.allWords().Encode() }

// key names the panel for the drawer, which only knows words.
func (p panel) key() string {
	if !p.open() {
		return ""
	}
	return p.allWords().Encode()
}

func panelAt(rc *router.Context) rx.Getter[panel] {
	return func(t *rx.Track) panel { return panelIn(func(word string) string { return rc.Query(t, word) }) }
}

// panelOf reads a panel's key back.
func panelOf(key string) panel {
	words, _ := url.ParseQuery(key)
	return panelIn(words.Get)
}

func panelIn(word func(string) string) panel {
	out := panel{names: word(viewKey) == namesView}
	for _, verb := range []string{editVerb, applyVerb, openVerb} {
		if id := word(verb); id != "" && id != "filters" {
			out.verb, out.id = verb, id
			break
		}
	}
	if out.adds() {
		out.seed = rules.Seed{TransactionID: word(transactionKey), Text: word(textKey), CategoryID: word(categoryKey)}
	}
	return out
}

// open shows a drawer in place of the one that is open.
func (p *page) open(at panel) { p.leave(at.words()) }

func (p *page) close() {
	keys := []string{openVerb, editVerb, applyVerb, textKey, transactionKey}
	if panelAt(p.rc)(rx.Untracked()).filledIn() {
		keys = append(keys, categoryKey)
	}
	design.CloseDrawer(p.rc, keys...)
}

// leave takes the words of the present drawer out of the address and puts others in. A filter stays.
func (p *page) leave(words url.Values) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	if panelAt(p.rc)(rx.Untracked()).filledIn() {
		query.Del(categoryKey)
	}
	for _, key := range []string{openVerb, editVerb, applyVerb, textKey, transactionKey} {
		query.Del(key)
	}
	for key, values := range words {
		query[key] = values
	}
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithScroll(false))
}

// show changes the view. What was searched for in the other one means nothing here. It takes the
// place of the address before, so that Back leaves the page.
func (p *page) show(names bool) {
	query := url.Values{}
	if names {
		query.Set(viewKey, namesView)
	}
	at := p.rc.Location(rx.Untracked())
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithReplace(), router.WithScroll(false))
}
