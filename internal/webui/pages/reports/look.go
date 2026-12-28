// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address besides the shared ones.
const (
	monthKey   = "month"
	yearKey    = "year"
	monthsKey  = "months"
	fromKey    = "from"
	toKey      = "to"
	againstKey = "against"
	bankKey    = "bank"
	kindKey    = "kind"
	accountKey = "account"
	byKey      = "by"
	sortKey    = "sort"
	viewKey    = "view"

	allTime     = "all"
	mostChanged = "change"

	monthLayout = "2006-01"
	yearLayout  = "2006"
)

// timeKeys are the words that say which days the page shows. One of them, or from and to, is in the
// address at a time.
var timeKeys = []string{monthKey, yearKey, monthsKey, fromKey, toKey}

// lookKeys are the words that change the figures.
var lookKeys = append([]string{againstKey, design.MemberKey, bankKey, kindKey, accountKey, byKey, sortKey}, timeKeys...)

// byIn is the way to list in an address. The kernel offers those that there are, and any other word means
// categories, as it does there.
func byIn(t *rx.Track, r *report, ways []reports.Way) reports.By {
	return oneOf(ways, reports.By(r.rc.Query(t, byKey)))
}

func oneOf(ways []reports.Way, asked reports.By) reports.By {
	if slices.ContainsFunc(ways, func(way reports.Way) bool { return way.By == asked }) {
		return asked
	}
	return reports.ByCategory
}

// asked is what the address asks for, as it is written there.
type asked struct{ month, year, months, from, to, against, member, bank, kind, account, by, sort string }

func (r *report) asked(t *rx.Track) asked {
	word := func(key string) string { return r.rc.Query(t, key) }
	return asked{
		month: word(monthKey), year: word(yearKey), months: word(monthsKey), from: word(fromKey), to: word(toKey), against: word(againstKey),
		member: word(design.MemberKey), bank: word(bankKey), kind: word(kindKey), account: word(accountKey), by: word(byKey), sort: word(sortKey),
	}
}

func (a asked) view() reports.View {
	return reports.View{
		Time: a.time(), Against: against(a.against), MemberIDs: ids(a.member), BankID: a.bank, Kind: reports.AccountKind(a.kind), AccountIDs: ids(a.account),
		By: reports.By(a.by), MostChanged: a.sort == mostChanged,
	}
}

// time is the time used last when the address has none, or one that nobody can read.
func (a asked) time() reports.Time {
	if day, err := time.Parse(monthLayout, a.month); err == nil {
		return reports.Time{Kind: reports.Month, From: day}
	}
	if day, err := time.Parse(yearLayout, a.year); err == nil {
		return reports.Time{Kind: reports.Year, From: day}
	}
	if a.months == allTime {
		return reports.Time{Kind: reports.AllDays}
	}
	if months, err := strconv.Atoi(a.months); err == nil && months > 0 {
		return reports.Time{Kind: reports.Months, Months: months}
	}
	from, noFrom := time.Parse(time.DateOnly, a.from)
	to, noTo := time.Parse(time.DateOnly, a.to)
	if noFrom == nil && noTo == nil {
		return reports.Time{Kind: reports.Days, From: from, To: to}
	}
	return reports.Time{}
}

func against(word string) reports.Against {
	switch known := reports.Against(word); known {
	case reports.TimeBefore, reports.YearBefore, reports.Nothing:
		return known
	}
	return reports.AsUsual
}

func ids(word string) []string {
	if word == "" {
		return nil
	}
	return strings.Split(word, ",")
}

// timeWords writes a time for the address.
func timeWords(time reports.Time) url.Values {
	switch time.Kind {
	case reports.Month:
		return url.Values{monthKey: {time.From.Format(monthLayout)}}
	case reports.Year:
		return url.Values{yearKey: {time.From.Format(yearLayout)}}
	case reports.Months:
		return url.Values{monthsKey: {strconv.Itoa(time.Months)}}
	case reports.AllDays:
		return url.Values{monthsKey: {allTime}}
	case reports.Days:
		return daysWords(time.From, time.To)
	}
	return url.Values{}
}

func daysWords(from, to time.Time) url.Values {
	return url.Values{fromKey: {from.Format(time.DateOnly)}, toKey: {to.Format(time.DateOnly)}}
}

// viewWords writes everything a saved view holds for the address.
func viewWords(view reports.View) url.Values {
	words := timeWords(view.Time)
	for key, value := range map[string]string{
		againstKey: string(view.Against), design.MemberKey: strings.Join(view.MemberIDs, ","), bankKey: view.BankID, kindKey: string(view.Kind),
		accountKey: strings.Join(view.AccountIDs, ","),
	} {
		if value != "" {
			words.Set(key, value)
		}
	}
	return words
}

// show puts words into the address in place of those named by keys. The new address takes the place
// of the one before, so that Back leaves the page instead of walking through every change.
func (r *report) show(keys []string, words url.Values) {
	at := r.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for _, key := range keys {
		query.Del(key)
	}
	for key, values := range words {
		query[key] = values
	}
	r.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithReplace(), router.WithScroll(false))
}

// set changes one word. An empty one goes away.
func (r *report) set(key, value string) {
	r.rc.SetQuery(key, value, router.WithReplace(), router.WithScroll(false))
}

// scope chooses the time and what it is compared with, and remembers both for the next visit. Beside them
// stand the filters, which rule the whole page as well. In a box of their own they are no wider than
// they need to be, so that they stay on the line of the time.
func (r *report) scope(ctx context.Context) h.Node {
	return h.If(design.Field(r.data, func(p reports.Page) bool { return !p.Empty }), func(ctx context.Context) h.Node {
		page := design.Field(r.data, func(p reports.Page) reports.Page { return p })
		asked := design.RangeOf(r.rc)
		return h.Fragment(design.TimeShown(ctx, r.rc, design.RangeOpts{
			Today: func(t *rx.Track) time.Time { return page(t).Today }, Against: true,
			Shown: func(t *rx.Track) design.Range {
				shown := rangeOf(page(t).Span.Time)
				shown.Against = asked(t).Against
				return shown
			},
			Choose: func(design.Range) {
				view := r.asked(rx.Untracked()).view()
				r.remember.Queue(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) { return r.area.Choose(ctx, view.Time, view.Against) }})
			},
		}), h.Div(r.filters(ctx, page)))
	})
}

// rangeOf is a time of the kernel as the control for it wants it.
func rangeOf(shown reports.Time) design.Range {
	switch shown.Kind {
	case reports.Month:
		return design.Range{Month: shown.From.Format(monthLayout)}
	case reports.Year:
		return design.Range{Year: shown.From.Format(yearLayout)}
	case reports.Months:
		return design.Range{Months: shown.Months}
	case reports.AllDays:
		return design.Range{All: true}
	}
	return design.Range{From: shown.From, To: shown.To}
}

func openAddress(id string) string { return "?" + design.OpenKey + "=" + url.QueryEscape(id) }
