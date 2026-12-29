// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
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
	monthsKey   = "months"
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

// drawerWords are all the words of a drawer, which leave the address with it.
var drawerWords = append([]string{groupKey, bankKey, ruleKey, kindKey, accountKey, toKey, amountKey, dayKey, extraKey, monthsKey}, verbs...)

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
		if id == spareID && out.sub != design.OpenNew {
			out.sub = "" // a rule can be added and deleted, and has no form of its own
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

// asked is what a drawer needs to load: its panel, and how many months of an account to show.
type asked struct {
	panel  panel
	months int
}

// The months of history an account can show. All of it is 0 for the kernel.
const (
	halfYear  = 6
	year      = 12
	allMonths = "all"
)

func monthsAt(rc *router.Context) rx.Getter[int] {
	return func(t *rx.Track) int {
		switch word := rc.Query(t, monthsKey); word {
		case allMonths:
			return 0
		case strconv.Itoa(year):
			return year
		}
		return halfYear
	}
}

func askedAt(rc *router.Context) rx.Getter[asked] {
	at, months := panelAt(rc), monthsAt(rc)
	return func(t *rx.Track) asked { return asked{at(t), months(t)} }
}

func (p *page) asked(t *rx.Track) panel { return panelAt(p.rc)(t) }

// reads reports a drawer to read: an account, or a list of groups, banks or rules. A form that was opened from one leads
// back to it.
func (p panel) reads() bool {
	return p.verb == openVerb && (p.account() != "" || subKey(p.id) != "" && p.sub == "")
}

// remember keeps which drawer a form was opened from. A form that follows another one was opened from the same.
func (p *page) remember(ctx context.Context) {
	at := panelAt(p.rc)
	var before panel
	rx.WatchSync(ctx, func(t *rx.Track) {
		switch now := at(t); {
		case now == before:
		case before.reads() && !now.reads():
			p.from, before = before, now
		case !before.open() || now.reads():
			p.from, before = panel{}, now
		default:
			before = now
		}
	})
}

// open shows a drawer in place of the one that is open.
func (p *page) open(at panel) { p.leave(at.words()) }

// back leaves a form for the drawer it was opened from, or for the page.
func (p *page) back() {
	if !p.from.open() {
		p.close()
		return
	}
	p.leave(p.from.words(), router.WithReplace())
}

// backTo is back for the forms of one account. Another page can open those, and then they lead to the account.
func (p *page) backTo(accountID string) func() {
	return func() {
		if !p.from.open() {
			p.from = panel{verb: openVerb, id: accountID}
		}
		p.back()
	}
}

func (p *page) close() {
	design.CloseDrawer(p.rc, drawerWords...)
}

// leave takes the words of the present drawer out of the address and puts others in.
func (p *page) leave(words url.Values, how ...router.NavOption) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for _, key := range drawerWords {
		query.Del(key)
	}
	for key, values := range words {
		query[key] = values
	}
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), append(how, router.WithScroll(false))...)
}
