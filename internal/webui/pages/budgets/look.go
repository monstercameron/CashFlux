// SPDX-License-Identifier: MIT

package budgets

import (
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The verbs of the address that open a drawer. One is open at a time.
const (
	openVerb  = design.OpenKey
	editVerb  = "edit"
	coverVerb = "cover"
)

// verbs are in the order in which they win when an address has several.
var verbs = []string{coverVerb, editVerb, openVerb}

// The words of ?open= that are not the id of a budget.
const (
	savingID   = "saving"
	everydayID = budgets.EverydayID
	planID     = "plan"
	closeID    = "close"
	adjustID   = "adjust"
	rulesID    = "rules"
	classesID  = "categories"
)

// once in a while people open these, and only who may change something.
var chores = []string{savingID, everydayID, planID, closeID, adjustID, rulesID, classesID}

// everyID stands for every overspent budget in ?cover=.
const everyID = "all"

// What fills in a form that opens: what a new budget is for, how a plan starts, and by how much all
// amounts change, in hundredths of a percent.
const (
	categoryKey = "category"
	startKey    = "start"
	byKey       = "by"
	fromKey     = "from"
	dayKey      = "day"
)

func drawerQueryKeys() []string {
	return append([]string{categoryKey, startKey, byKey, fromKey, dayKey}, verbs...)
}

// panel says which drawer is open and for what.
type panel struct{ verb, id, category, from string }

func (p panel) open() bool { return p != panel{} }

// adds reports that the drawer is the form for a new budget.
func (p panel) adds() bool { return p.verb == openVerb && p.id == design.OpenNew }

// changes reports that the drawer changes something, which a view-only member may not do.
func (p panel) changes() bool { return p.verb != openVerb || p.adds() || slices.Contains(chores, p.id) }

// plain reports that the drawer needs nothing but what the page knows already.
func (p panel) plain() bool {
	return p.verb == openVerb && (p.id == savingID || p.id == everydayID || p.id == adjustID)
}

// words are the panel in the address.
func (p panel) words() url.Values {
	out := url.Values{}
	if p.open() {
		out.Set(p.verb, p.id)
	}
	if p.category != "" {
		out.Set(categoryKey, p.category)
	}
	if p.from != "" {
		out.Set(fromKey, p.from)
	}
	return out
}

// key names the panel for the drawer, which only knows words.
func (p panel) key() string { return p.words().Encode() }

func (p panel) href() string { return "?" + p.key() }

// panelOf reads a panel's key back.
func panelOf(key string) panel {
	words, _ := url.ParseQuery(key)
	return panelIn(words.Get)
}

func panelIn(word func(string) string) panel {
	for _, verb := range verbs {
		if id := word(verb); id != "" {
			out := panel{verb: verb, id: id}
			if out.adds() {
				out.category = word(categoryKey)
			}
			if out.verb == coverVerb {
				out.from = word(fromKey)
			}
			return out
		}
	}
	return panel{}
}

func (p *plan) period() design.PeriodOpts {
	return design.PeriodOpts{Today: p.today}
}

// view is what the address asks the kernel for.
func (p *plan) view(t *rx.Track) budgets.View {
	days := design.PeriodDays(p.rc, p.period())(t)
	if p.rc.Query(t, viewKey) == yearView && p.rc.Query(t, "month") == "" {
		year := design.PeriodDays(p.rc, p.years())(t).From.Year()
		if year != p.today(t).Year() {
			from := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
			days = design.Days{From: from, To: from.AddDate(0, 1, -1)}
		}
	}
	return budgets.View{From: days.From, To: days.To, MemberID: p.rc.Query(t, design.MemberKey)}
}

// asked is what a drawer needs to load: its panel, and a day in the period of the budget. The
// budgets of one page run for a week, a month or a year, so each has its own.
type asked struct {
	panel  panel
	day    time.Time
	member string
}

func (p *plan) asked(t *rx.Track) asked {
	view := p.view(t)
	day, today := view.From, p.today(t)
	if !today.Before(view.From) && !today.After(view.To) {
		day = today
	}
	out := asked{panel: panelIn(func(word string) string { return p.rc.Query(t, word) }), day: day, member: view.MemberID}
	page, _ := p.data.Get(t)
	if page.Pool != nil && out.panel.adds() && p.canEdit() {
		// With one amount for everything there is no budget to add. Whoever asks for one, such as the first steps,
		// gets to the amount.
		out.panel = panel{verb: openVerb, id: everydayID}
	}
	if raw := p.rc.Query(t, dayKey); raw != "" {
		if exact, err := time.Parse(time.DateOnly, raw); err == nil {
			out.day = exact
			return out
		}
	}
	for _, line := range page.Budgets {
		if line.ID == out.panel.id && (out.day.Before(line.From) || out.day.After(line.To)) {
			out.day = line.From
		}
	}
	return out
}

// drawerKind says whether an address has a reading drawer open (a budget, Finish month, or How you budget)
// or a form.
func drawerKind(words url.Values) design.DrawerKind {
	switch at := panelIn(words.Get); {
	case !at.open():
		return design.NoDrawer
	case at.verb == openVerb && (!at.changes() || at.id == closeID || at.id == rulesID):
		return design.ReadingDrawer
	}
	return design.FormDrawer
}

// open shows a drawer in place of the one that is open.
func (p *plan) open(at panel) { p.leave(at.words()) }

// back leaves a form for the drawer it was opened from, or for the page.
func (p *plan) back() {
	if p.wayBack == nil || !p.wayBack.Go() {
		p.close()
	}
}

// backTo is back for the forms of one budget. Another page can open those, and then they lead to the budget.
func (p *plan) backTo(id string) func() {
	return func() {
		if p.wayBack == nil || !p.wayBack.Go() {
			p.leave(panel{verb: openVerb, id: id}.words(), router.WithReplace())
		}
	}
}

func (p *plan) close() {
	from := p.planFrom
	p.planFrom = ""
	if at := p.asked(rx.Untracked()).panel; at.verb == openVerb && at.id == planID && from != "" {
		if u, err := url.Parse(from); err == nil && drawerKind(u.Query()) == design.NoDrawer {
			p.rc.Back()
			return
		} else if err == nil {
			q := u.Query()
			for _, key := range drawerQueryKeys() {
				q.Del(key)
			}
			p.rc.Navigate(strings.TrimSuffix(u.Path+"?"+q.Encode(), "?"), router.WithReplace(), router.WithScroll(false))
			return
		}
	}
	design.CloseDrawer(p.rc, drawerQueryKeys()...)
}

// leave takes the words of the present drawer out of the address and puts others in.
func (p *plan) leave(words url.Values, how ...router.NavOption) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for _, key := range drawerQueryKeys() {
		query.Del(key)
	}
	for key, values := range words {
		query[key] = values
	}
	opts := append([]router.NavOption{router.WithScroll(false)}, how...)
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), opts...)
}

// planFor opens the plan of another month.
func (p *plan) planFor(month time.Time) {
	at := p.rc.Location(rx.Untracked())
	p.planFrom = strings.TrimSuffix(at.Path+"?"+at.RawQuery, "?")
	p.rc.Navigate(p.elsewhere("month", month.Format("2006-01"), openVerb, planID), router.WithScroll(false))
}

// elsewhere is the address of this page with other words and the same member.
func (p *plan) elsewhere(words ...string) string {
	if member := p.rc.Query(rx.Untracked(), design.MemberKey); member != "" {
		words = append(words, design.MemberKey, member)
	}
	return pageOf(p.rc.Location(rx.Untracked()).Path, words...)
}

// pageOf is the address of another page.
func pageOf(path string, words ...string) string {
	query := url.Values{}
	for i := 0; i+1 < len(words); i += 2 {
		query.Set(words[i], words[i+1])
	}
	return path + "?" + query.Encode()
}
