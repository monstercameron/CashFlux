// SPDX-License-Identifier: MIT

package accounts

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address besides the shared ones.
const (
	viewKey     = "view"
	archivedKey = "archived"
	daysKey     = "days"
)

// look is what the address asks the page to list.
type look struct {
	by             accounts.Grouping
	member, search string
	archived       bool
}

func lookAt(rc *router.Context) rx.Getter[look] {
	return func(t *rx.Track) look {
		out := look{member: rc.Query(t, design.MemberKey), search: rc.Query(t, design.SearchKey), archived: rc.Query(t, archivedKey) != ""}
		switch by := accounts.Grouping(rc.Query(t, viewKey)); by {
		case accounts.ByKind, accounts.ByBank, accounts.ByGroup:
			out.by = by
		}
		return out
	}
}

// view asks the kernel for it.
func (l look) view() accounts.View {
	return accounts.View{By: l.by, MemberID: l.member, Search: l.search, Archived: l.archived}
}

// The verbs of the address that open a drawer. One is open at a time.
const (
	openVerb    = design.OpenKey
	confirmVerb = "confirm"
	matchVerb   = "match"
	editVerb    = "edit"
	attachVerb  = "attach"
	settleVerb  = "settle"
)

// verbs are in the order in which they win when an address has several.
var verbs = []string{confirmVerb, matchVerb, editVerb, attachVerb, settleVerb, openVerb}

// The words of ?open= that are not the id of an account.
const (
	confirmID  = "confirm"
	transferID = "transfer"
	groupsID   = "groups"
	banksID    = "banks"
	spareID    = "spare"
)

// The words that say more about a drawer: which group, bank or rule its form is for, and what a
// transfer starts with. The source is not called "from", because that means a day on other pages.
const (
	groupKey   = "group"
	bankKey    = "bank"
	ruleKey    = "rule"
	accountKey = "account"
	toKey      = "to"
	amountKey  = "amount"
	dayKey     = "day"
	extraKey   = "extra"
	kindKey    = "kind"
)

// panel says which drawer is open and for what.
type panel struct {
	verb, id string
	// sub is the group, bank or rule whose form is open.
	sub string
	// kind pre-selects the account type when adding a new account.
	kind string
	// The accounts a transfer starts with, the amount in the currency of the first, and the day.
	from, to, amount, day string
	// extra marks a transfer link as an extra payment rather than paying a scheduled bill.
	extra bool
}

func (p panel) open() bool { return p != panel{} }

// adds reports that the drawer is the form for a new account.
func (p panel) adds() bool { return p.verb == openVerb && p.id == design.OpenNew }

// updates reports that the drawer is the one to go through balances with.
func (p panel) updates() bool {
	return p.verb == confirmVerb || p.verb == openVerb && p.id == confirmID
}

// account is the account the drawer is about, or "".
func (p panel) account() string {
	switch {
	case p.verb != openVerb:
		return p.id
	case p.adds() || p.id == confirmID || p.id == transferID || subKey(p.id) != "":
		return ""
	}
	return p.id
}

// subKey is the word for the record whose form a drawer with a list can show.
func subKey(id string) string {
	return map[string]string{groupsID: groupKey, banksID: bankKey, spareID: ruleKey}[id]
}

// words are the panel in the address.
func (p panel) words() url.Values {
	out := url.Values{}
	for key, value := range map[string]string{p.verb: p.id, subKey(p.id): p.sub, kindKey: p.kind, accountKey: p.from, toKey: p.to, amountKey: p.amount, dayKey: p.day} {
		if key != "" && value != "" {
			out.Set(key, value)
		}
	}
	if p.extra {
		out.Set(extraKey, "1")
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
	for _, verb := range verbs {
		id := word(verb)
		if id == "" || id == "filters" {
			continue
		}
		out := panel{verb: verb, id: id}
		if verb != openVerb {
			return out
		}
		if key := subKey(id); key != "" {
			out.sub = word(key)
		}
		if id == design.OpenNew {
			out.kind = word(kindKey)
		}
		if id == transferID {
			out.from, out.to, out.amount, out.day = word(accountKey), word(toKey), word(amountKey), word(dayKey)
			out.extra = word(extraKey) == "1"
		}
		return out
	}
	return panel{}
}

// asked is what a drawer needs to load: its panel, and how many days of an account to show.
type asked struct {
	panel panel
	days  int
}

// The days of history an account can show. All of it is 0 for the kernel.
const (
	quarter = 90
	year    = 365
	allDays = "all"
)

func daysAt(rc *router.Context) rx.Getter[int] {
	return func(t *rx.Track) int {
		switch word := rc.Query(t, daysKey); word {
		case allDays:
			return 0
		case strconv.Itoa(year):
			return year
		}
		return quarter
	}
}

func askedAt(rc *router.Context) rx.Getter[asked] {
	at, days := panelAt(rc), daysAt(rc)
	return func(t *rx.Track) asked { return asked{at(t), days(t)} }
}

func (p *page) asked(t *rx.Track) panel { return panelAt(p.rc)(t) }

// open shows a drawer in place of the one that is open.
func (p *page) open(at panel) { p.leave(at.words()) }

func (p *page) close() {
	design.CloseDrawer(p.rc, append([]string{groupKey, bankKey, ruleKey, kindKey, accountKey, toKey, amountKey, dayKey, extraKey, daysKey}, verbs...)...)
}

// leave takes the words of the present drawer out of the address and puts others in.
func (p *page) leave(words url.Values) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for _, key := range append([]string{groupKey, bankKey, ruleKey, kindKey, accountKey, toKey, amountKey, dayKey, extraKey, daysKey}, verbs...) {
		query.Del(key)
	}
	for key, values := range words {
		query[key] = values
	}
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithScroll(false))
}

// put changes what the page shows. It takes the place of the address before, so that Back leaves the
// page instead of walking through every change.
func (p *page) put(key, value string) {
	p.rc.SetQuery(key, value, router.WithReplace(), router.WithScroll(false))
}
