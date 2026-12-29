// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address besides the shared ones.
const (
	accountKey  = "account"
	groupKey    = "group"
	archivedKey = "archived"
	titleKey    = "title"
	amountKey   = "amount"
	byKey       = "by"
	placeKey    = "in"
	tryKey      = "try"
	withKey     = "with"
	byAccount   = "account"
)

// look is what the address asks the page to list.
type look struct {
	view goals.View
	// places lists the accounts with their goals instead of the goals.
	places bool
}

func lookAt(rc *router.Context) rx.Getter[look] {
	return func(t *rx.Track) look {
		out := look{view: goals.View{MemberID: rc.Query(t, design.MemberKey), AccountID: rc.Query(t, accountKey), Finished: rc.Query(t, archivedKey) != "", CourseLimit: mostWays}}
		out.places = rc.Query(t, groupKey) == byAccount || out.view.AccountID != ""
		return out
	}
}

// The verbs of the address that open a drawer about one goal, besides design.OpenKey.
const (
	editVerb   = "edit"
	asideVerb  = "aside"
	takeVerb   = "take"
	locateVerb = "locate"
	pauseVerb  = "pause"
	photoVerb  = "photo"
)

// verbs are in the order in which they win when an address has several.
var verbs = []string{editVerb, asideVerb, takeVerb, locateVerb, pauseVerb, photoVerb, design.OpenKey}

// The words of ?open= that are not the id of a goal.
const (
	asideID    = "aside"
	orderID    = "order"
	roundUpsID = "roundups"
)

// panel says which drawer is open and for what.
type panel struct {
	verb, id string
	// place is the account money is taken from or set aside in.
	place string
	// title, amount, by and member fill in the form for a new goal.
	title, amount, by, member string
}

// goal reports that the drawer is about one goal.
func (p panel) goal() bool {
	return p.id != "" && (p.verb != design.OpenKey || p.id != design.OpenNew && p.id != asideID && p.id != orderID && p.id != roundUpsID)
}

func (p panel) words() url.Values {
	out := url.Values{}
	for key, value := range map[string]string{p.verb: p.id, placeKey: p.place, titleKey: p.title, amountKey: p.amount, byKey: p.by} {
		if key != "" && value != "" {
			out.Set(key, value)
		}
	}
	return out
}

func (p panel) href() string { return "?" + p.words().Encode() }

// key names the panel for the drawer, which only knows words.
func (p panel) key() string { return p.words().Encode() }

func panelAt(rc *router.Context, t *rx.Track) panel {
	return panelIn(func(word string) string { return rc.Query(t, word) })
}

// panelOf reads a panel's key back.
func panelOf(key string) panel {
	words, _ := url.ParseQuery(key)
	return panelIn(words.Get)
}

func panelIn(word func(string) string) panel {
	for _, verb := range verbs {
		id := word(verb)
		if id == "" {
			continue
		}
		out := panel{verb: verb, id: id}
		switch {
		case verb == asideVerb, verb == takeVerb:
			out.place = word(placeKey)
		case verb == design.OpenKey && id == design.OpenNew:
			out.title, out.amount, out.by, out.member = word(titleKey), word(amountKey), word(byKey), word(design.MemberKey)
		}
		return out
	}
	return panel{}
}

// show opens a drawer in place of the one that is open.
func (p *page) show(at panel) { p.leave(at.words()) }

// openGoal shows a goal.
func (p *page) openGoal(id string) { p.show(panel{verb: design.OpenKey, id: id}) }

// done closes a form: back to where it was opened, which is the goal it is about, or to the page.
func (p *page) done(ctx context.Context, at panel) func() {
	if at.verb != design.OpenKey && at.goal() {
		return design.LeaveForm(ctx, func() { p.openGoal(at.id) })
	}
	return p.close
}

func (p *page) close() {
	design.CloseDrawer(p.rc, append([]string{titleKey, amountKey, byKey, placeKey}, verbs...)...)
}

// leave takes the words of the present drawer out of the address and puts others in.
func (p *page) leave(words url.Values) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for _, key := range append([]string{titleKey, amountKey, byKey, placeKey}, verbs...) {
		query.Del(key)
	}
	for key, values := range words {
		query[key] = values
	}
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithScroll(false))
}

// put changes what the page lists. It takes the place of the address before, so that Back leaves the
// page instead of walking through every change.
func (p *page) put(words map[string]string) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for key, value := range words {
		if query.Del(key); value != "" {
			query.Set(key, value)
		}
	}
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithReplace(), router.WithScroll(false))
}
