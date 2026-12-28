// SPDX-License-Identifier: MIT

package assistant

import (
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address.
const (
	viewKey  = "view"
	wordsKey = "q"
	aboutKey = "about"

	sendKey   = "send"
	reviewKey = "review"
	whyKey    = "why"
	editKey   = "edit"
)

// The views. askView is the standard one and not in the address.
const (
	askView         = "ask"
	insightsView    = "insights"
	automationsView = "automations"
)

// drawers are the words that open something beside the page. One is open at a time.
var drawers = []string{sendKey, reviewKey, whyKey, editKey}

func (p *page) view(t *rx.Track) string {
	if at := p.rc.Query(t, viewKey); at == insightsView || at == automationsView {
		return at
	}
	return askView
}

func (p *page) shows(view string) rx.Getter[bool] {
	return func(t *rx.Track) bool { return p.view(t) == view && !p.isOpen(t) }
}

// isOpen reports that a conversation is open.
func (p *page) isOpen(t *rx.Track) bool { return p.rc.Query(t, design.OpenKey) != "" }

// panel is what is open beside the page: one of drawers and the id it is about.
type panel struct{ word, id string }

func (p *page) panel(t *rx.Track) panel {
	for _, word := range drawers {
		if id := p.rc.Query(t, word); id != "" {
			return panel{word, id}
		}
	}
	return panel{}
}

// goTo puts a word into the address and takes out what was open beside the page. The path goes with
// it, because the router reads an address of words alone as one of the home page.
func (p *page) goTo(word, id string) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for _, other := range append(slices.Clone(drawers), aboutKey) {
		query.Del(other)
	}
	query.Set(word, id)
	if id == "" {
		query.Del(word)
	}
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithScroll(word == design.OpenKey))
}

// closePanel closes what is open beside the page and leaves the rest as it is.
func (p *page) closePanel() {
	if at := p.panel(rx.Untracked()); at.word != "" {
		design.CloseDrawer(p.rc, at.word)
	}
}

func to(path, word, id string) string {
	return path + "?" + word + "=" + url.QueryEscape(id)
}

// fixes are the pages that settle a finding, with the word that opens the record there.
var fixes = map[assistant.Fix]struct{ label, path, word string }{
	assistant.FixCompare: {"web.assistant.look.compare", "/duplicates", design.OpenKey},
	assistant.FixPay:     {"web.assistant.look.pay", "/recurring", "pay"},
	assistant.FixConfirm: {"web.assistant.look.balance", "/accounts", "confirm"},
	assistant.FixPayment: {"web.assistant.look.payment", "/transactions", design.OpenKey},
	assistant.FixBill:    {"web.assistant.look.bill", "/recurring", design.OpenKey},
	assistant.FixSort:    {"web.assistant.look.sort", "/transactions", "category"},
}

// toLookAt returns a finding for somebody who may only look: a bill to pay is a bill to see, and what else
// only a change settles has no button.
func toLookAt(f assistant.Finding) assistant.Finding {
	switch f.Fix {
	case assistant.FixPay:
		f.Fix = assistant.FixBill
	case assistant.FixConfirm, assistant.FixSort:
		f.Fix = assistant.FixNothing
	}
	return f
}

// fixHref leads to where a finding is settled, or nowhere.
func fixHref(f assistant.Finding) string {
	fix, known := fixes[f.Fix]
	switch {
	case !known || len(f.Each) > 0:
		return ""
	case f.Fix == assistant.FixPay:
		query := url.Values{fix.word: {f.RecordID}}
		if !f.Says.Day.IsZero() {
			query.Set("due", f.Says.Day.Format(time.DateOnly))
		}
		return fix.path + "?" + query.Encode()
	case f.Fix == assistant.FixSort:
		query := url.Values{fix.word: {"none"}}
		if !f.Says.Day.IsZero() && !f.Says.Until.IsZero() {
			query.Set("from", f.Says.Day.Format(time.DateOnly))
			query.Set("to", f.Says.Until.Format(time.DateOnly))
		}
		return fix.path + "?" + query.Encode()
	}
	return to(fix.path, fix.word, f.RecordID)
}

// places are the pages that own a figure or a check.
var places = map[assistant.Owner]struct{ label, path string }{
	assistant.OfHome:         {"web.assistant.of.home", "/"},
	assistant.OfTransactions: {"web.assistant.of.transactions", "/transactions"},
	assistant.OfAccounts:     {"web.assistant.of.accounts", "/accounts"},
	assistant.OfBills:        {"web.assistant.of.bills", "/recurring"},
	assistant.OfBudgets:      {"web.assistant.of.budgets", "/budgets"},
	assistant.OfGoals:        {"web.assistant.of.goals", "/goals"},
	assistant.OfWorth:        {"web.assistant.of.worth", "/networth"},
	assistant.OfPlanning:     {"web.assistant.of.planning", "/planning"},
	assistant.OfTasks:        {"web.assistant.of.tasks", "/todo"},
}

// figureHref leads to the page that shows a figure.
func figureHref(f assistant.Figure) string {
	query := url.Values{}
	word := design.OpenKey
	if f.Owner == assistant.OfTransactions && f.Says.Kind != assistant.FigurePayment {
		word = "category"
	}
	if f.ID != "" {
		query.Set(word, f.ID)
	}
	if !f.From.IsZero() && f.Says.Kind != assistant.FigurePayment { // the payment itself opens
		if f.Owner == assistant.OfBudgets {
			query.Set("month", f.From.Format("2006-01"))
		} else {
			query.Set("from", f.From.Format(time.DateOnly))
			query.Set("to", f.To.Format(time.DateOnly))
		}
	}
	if path := places[f.Owner].path; len(query) > 0 {
		return path + "?" + query.Encode()
	} else {
		return path
	}
}

// key names a panel for the drawer, and panelOf reads it back.
func (p panel) key() string {
	if p.word == "" {
		return ""
	}
	return p.word + " " + p.id
}

func panelOf(key string) panel {
	word, id, _ := strings.Cut(key, " ")
	return panel{word, id}
}
