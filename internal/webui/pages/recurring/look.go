// SPDX-License-Identifier: MIT

package recurring

import (
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// maxCalendarAheadDays matches recurring.longestAgenda so the Calendar view never requests a range
// the kernel rejects.
const maxCalendarAheadDays = 800

func latestCalendarMonth(today time.Time) time.Time {
	latest := today.AddDate(0, 0, maxCalendarAheadDays)
	first := time.Date(latest.Year(), latest.Month(), 1, 0, 0, 0, 0, time.UTC)
	if first.AddDate(0, 1, -1).After(latest) {
		first = first.AddDate(0, -1, 0)
	}
	return first
}

// The words of the address besides the shared ones.
const (
	viewKey    = "view"
	kindKey    = "kind"
	monthKey   = "month"
	dayKey     = "day"
	accountKey = "account"
	budgetKey  = "budget"
	// categoryKey, titleKey and amountKey fill in the form.
	categoryKey = "category"
	titleKey    = "title"
	amountKey   = "amount"
	// Distinct prefill query params used by cross-page links like "Make this a bill" so closing or
	// saving the drawer never leaves Bills filtered or pollutes the next "Add bill".
	startAccountKey  = "startAccount"
	startCategoryKey = "startCategory"
	startDayKey      = "startDay"
	startCurrencyKey = "startCurrency"
	startTitleKey    = "startTitle"
	startAmountKey   = "startAmount"
	startWayKey      = "startWay"
	// startPaidWithKey is the transaction that the bill is made from.
	startPaidWithKey = "startPaidWith"
)

// The three views. The first one is not in the address.
const (
	aheadView    = "ahead"
	calendarView = "calendar"
	allView      = "all"
)

// kinds are the words for the kinds of items, in the order of the page.
var kinds = []struct {
	word string
	kind recurring.Kind
}{
	{"bill", recurring.Commitment}, {"subscription", recurring.Subscription}, {"debt", recurring.DebtPayment}, {"income", recurring.Income},
}

// look is what the address asks the page to show. A word nobody can read counts as left out, so
// that an old or mistyped link still shows the bills.
type look struct {
	layout string
	kind   recurring.Kind
	// days are the month of the calendar.
	days design.Days
	// These leave rows out of all three views. What the page says first is about the whole household.
	account, budget, search string
}

func lookAt(rc *router.Context, today rx.Getter[time.Time]) rx.Getter[look] {
	month := design.PeriodDays(rc, design.PeriodOpts{Today: today})
	return func(t *rx.Track) look {
		out := look{layout: aheadView, account: rc.Query(t, accountKey), budget: rc.Query(t, budgetKey), search: rc.Query(t, design.SearchKey)}
		switch rc.Query(t, viewKey) {
		case calendarView:
			out.layout, out.days = calendarView, month(t)
			if rc.Query(t, monthKey) == "" {
				if day, err := time.Parse(time.DateOnly, rc.Query(t, dayKey)); err == nil && kernel.CheckDay("", day) == nil {
					first := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
					out.days = design.Days{From: first, To: first.AddDate(0, 1, -1)}
				}
			}
			if now := today(t); !now.IsZero() && out.days.To.After(now.AddDate(0, 0, maxCalendarAheadDays)) {
				first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
				out.days = design.Days{From: first, To: first.AddDate(0, 1, -1)}
			}
		case allView:
			out.layout = allView
		}
		for _, k := range kinds {
			if rc.Query(t, kindKey) == k.word {
				out.kind = k.kind
			}
		}
		return out
	}
}

// view asks the kernel for it.
func (l look) view() recurring.View {
	return recurring.View{From: l.days.From, To: l.days.To, Kind: l.kind, AccountID: l.account, BudgetID: l.budget, Search: l.search}
}

// filtered reports that rows are left out.
func (l look) filtered() bool { return l.kind != "" || l.account+l.budget+l.search != "" }

// show changes what the page shows: an empty value takes a word out of the address. The new
// address takes the place of the one before, so that Back leaves the page instead of walking
// through every change.
func (p *page) show(words map[string]string) {
	p.rc.Navigate(p.address(words), router.WithReplace(), router.WithScroll(false))
}

// address is that of the page now without some words, and with others changed.
func (p *page) address(change map[string]string, without ...string) string {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for _, key := range without {
		query.Del(key)
	}
	for key, value := range change {
		if value == "" {
			query.Del(key)
		} else {
			query.Set(key, value)
		}
	}
	return strings.TrimSuffix(at.Path+"?"+query.Encode(), "?")
}

// The verbs of the address that open a drawer. One is open at a time.
const (
	openVerb  = design.OpenKey
	editVerb  = "edit"
	payVerb   = "pay"
	priceVerb = "price"
	foundVerb = "found"
	moveVerb  = "move"
)

var verbs = []string{editVerb, payVerb, moveVerb, priceVerb, foundVerb, openVerb}

// The words of ?open= that are not the id of an item or a bill.
const (
	checkID = "check"
	sumID   = "sum"
	keepID  = "keep"
	helpID  = "help"
	dayID   = "day"
)

// Words that say more about the drawer: which due date to pay, and which way a new item goes.
const (
	dueKey = "due"
	wayKey = "way"
)

var drawerKeys = append(slices.Clone(verbs),
	dueKey, wayKey, titleKey, amountKey,
	startAccountKey, startCategoryKey, startDayKey, startCurrencyKey, startTitleKey, startAmountKey, startWayKey, startPaidWithKey,
)

// The payment that is tried on another day: its bill, the day it is due and the day it is tried on.
const (
	tryKey = "try"
	wasKey = "was"
	onKey  = "on"
)

// panel says which drawer is open and for what.
type panel struct{ verb, id string }

func (p panel) String() string {
	if p.id == "" {
		return ""
	}
	return p.verb + " " + p.id
}

// adds reports that the drawer is the form for a new item.
func (p panel) adds() bool { return p == panel{openVerb, design.OpenNew} }

// href is the address of the drawer on this page. It keeps the rest of the address.
func (p panel) href() string { return "?" + url.Values{p.verb: {p.id}}.Encode() }

// href is the address of a drawer on this page, keeping view and filters while clearing stale drawer words.
func (p *page) href(at panel) string {
	return p.address(map[string]string{at.verb: at.id}, drawerKeys...)
}

func panelIn(get func(string) string) panel {
	for _, verb := range verbs {
		if id := get(verb); id != "" && id != "filters" {
			return panel{verb, id}
		}
	}
	return panel{}
}

func panelAt(rc *router.Context) rx.Getter[panel] {
	return func(t *rx.Track) panel {
		return panelIn(func(verb string) string { return rc.Query(t, verb) })
	}
}

func drawerKind(words url.Values) design.DrawerKind {
	switch at := panelIn(words.Get); {
	case at == (panel{}):
		return design.NoDrawer
	case at.verb == editVerb, at.verb == payVerb, at.verb == moveVerb, at.adds(), at == panel{openVerb, keepID}:
		return design.FormDrawer
	default:
		return design.ReadingDrawer
	}
}

// open shows a drawer in place of the one that is open. more are words for that drawer, each followed
// by its value.
func (p *page) open(at panel, more ...string) {
	words := map[string]string{}
	if at.id != "" {
		words[at.verb] = at.id
	}
	for i := 0; i+1 < len(more); i += 2 {
		words[more[i]] = more[i+1]
	}
	p.rc.Navigate(p.address(words, drawerKeys...), router.WithScroll(false))
}

// back leaves a form for the drawer it was opened from, or for the page.
func (p *page) back() {
	if !p.wayBack.Go() {
		p.close()
	}
}

func (p *page) close() { design.CloseDrawer(p.rc, drawerKeys...) }
