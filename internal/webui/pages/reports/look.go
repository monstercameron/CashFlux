// SPDX-License-Identifier: MIT

package reports

import (
	"cmp"
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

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

// scope chooses the time. It stands in for design.TimeShown, which will have every month and any
// two days as well; a time that only the address can ask for is among the choices while it is shown.
func (r *report) scope(ctx context.Context) h.Node {
	return h.If(design.Field(r.data, func(p reports.Page) bool { return !p.Empty }), func(ctx context.Context) h.Node {
		page := design.Field(r.data, func(p reports.Page) reports.Page { return p })
		chosen := rx.New("")
		rx.WatchSync(ctx, func(t *rx.Track) {
			chosen.Set(cmp.Or(timeWords(r.asked(t).time()).Encode(), timeWords(page(t).Span.Time).Encode()))
		})
		return kit.Select(ctx, kit.SelectOpts{
			Common: kit.Common{ID: "time", AriaLabel: kit.Msg("web.reports.time")}, Value: chosen, OnChange: r.choose,
			OptionsFn: func(t *rx.Track) []kit.Option { return times(ctx, page(t), chosen.Get(t)) },
		})
	})
}

func times(ctx context.Context, p reports.Page, chosen string) []kit.Option {
	option := func(time reports.Time, label string) kit.Option {
		return kit.Option{Value: timeWords(time).Encode(), Label: kit.Lit(label)}
	}
	options := []kit.Option{option(reports.Time{Kind: reports.Months, Months: 1}, i18n.T(ctx, "web.reports.time.now"))}
	for _, months := range []int{3, 6, 12, 24} {
		options = append(options, option(reports.Time{Kind: reports.Months, Months: months}, plural(ctx, "web.reports.time.last", months)))
	}
	options = append(options,
		option(reports.Time{Kind: reports.Year, From: p.Today}, i18n.T(ctx, "web.reports.time.thisYear")),
		option(reports.Time{Kind: reports.AllDays}, i18n.T(ctx, "web.reports.time.all")))
	for _, known := range options {
		if known.Value == chosen {
			return options
		}
	}
	return append(options, kit.Option{Value: chosen, Label: kit.Lit(timeName(ctx, p))})
}

// choose shows another time and remembers it for the next visit.
func (r *report) choose(words string) {
	chosen, _ := url.ParseQuery(words)
	r.show(timeKeys, chosen)
	view := r.asked(rx.Untracked()).view()
	r.remember.Queue(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) { return r.area.Choose(ctx, view.Time, view.Against) }})
}

func openAddress(id string) string { return "?" + design.OpenKey + "=" + url.QueryEscape(id) }
