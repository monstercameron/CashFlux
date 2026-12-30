// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// found says what there is to show.
type found int

const (
	something found = iota
	// nothingYet is a household without a transaction, nothingThen a time without one, notYet such a
	// time that has not begun, and noMatch filters that leave none.
	nothingYet
	nothingThen
	notYet
	noMatch
)

func (s sheet) found() found {
	switch {
	case s.Empty:
		return nothingYet
	case s.look.layout != listing || s.Count > 0:
		return something
	case s.look.filtered():
		return noMatch
	case s.From.After(s.Today):
		return notYet
	}
	return nothingThen
}

// shape is what decides which view stands on the page. While it stays the same, the view is only
// updated.
type shape struct {
	found  found
	layout layout
	by     transactions.By
	table  bool
	// These are the columns of a table.
	forSome, balances, edits, oneAccount, severalPayments bool
}

// evidence is the tools and below them the days of the month and the list, or why there is nothing in
// it. The tools come first: they are what people reach for, the filters are for the days too, and a
// search takes the days away, which must not move the field somebody types in.
func (p *ledger) evidence(ctx context.Context, s rx.Getter[sheet]) h.Node {
	now := func(t *rx.Track) shape {
		s := s(t)
		out := shape{found: s.found(), layout: s.look.layout, by: s.look.by, table: s.look.table()}
		if out.table {
			out.by, out.forSome, out.balances, out.edits, out.oneAccount = "", s.forSome, s.Balances, s.CanEdit, s.aboutAccount()
		} else if s.look.reviewTable() {
			out.table, out.forSome, out.edits, out.oneAccount, out.severalPayments = true, s.review.Members, s.CanEdit, s.aboutAccount(), s.review.SeveralPayments
		}
		return out
	}
	return h.IfElse(func(t *rx.Track) bool { return s(t).found() == nothingYet }, p.empty, func(ctx context.Context) h.Node {
		// The browser gets a turn before the list, so that a tap does not wait for the tools and the list.
		stage := design.NewStage(ctx, design.StageOptions{Initial: 1})
		return h.Fragment(stage.Listeners(), widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node { return p.tools(ctx, s) },
			func(ctx context.Context) h.Node { return p.stripOf(ctx, s) },
			func(ctx context.Context) h.Node {
				return stage.Wrap(ctx, 1, 0, func(context.Context) h.Node {
					return h.Key(now, func(ctx context.Context, now shape) h.Node { return p.shown(ctx, now, s) })
				})
			},
		}}))
	})
}

func (p *ledger) shown(ctx context.Context, now shape, s rx.Getter[sheet]) h.Node {
	switch {
	case now.found == nothingYet:
		return h.Fragment()
	case now.found != something:
		return p.nothing(ctx, now.found, s)
	case now.layout == reviewing:
		return p.waiting(ctx, now, s)
	case now.layout == calendar:
		return p.calendar(ctx, s)
	}
	if now.table {
		return p.table(ctx, now, s)
	}
	o := design.RowsOpts{
		Label: kit.Msg("web.transactions.title"), Abreast: true, Selection: p.chosen, Keys: p.keys(), Pointed: p.pointed,
	}
	base := rx.NewMemo(ctx, func(t *rx.Track) *[]design.Group {
		g := p.baseGroups(ctx, s(t))
		return &g
	})
	if grouped(now.by) {
		o.OnFold = p.fold
		o.Groups = func(t *rx.Track) []design.Group { return applyUnfolded(*base.Get(t), p.unfolded.Get(t)) }
	} else {
		o.Groups = func(t *rx.Track) []design.Group { return *base.Get(t) }
	}
	top := &h.ElRef{}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return h.Div(h.Ref(top), design.Rows(ctx, o)) },
		func(ctx context.Context) h.Node {
			if grouped(now.by) {
				return h.Fragment()
			}
			return p.pager(ctx, s, top)
		},
		func(ctx context.Context) h.Node { return p.elsewhere(ctx, s) },
		func(ctx context.Context) h.Node {
			if p.chosen == nil {
				return h.Fragment()
			}
			return design.SelectionBar(ctx, p.chosen, p.bulk(ctx))
		},
	}})
}

// grouped reports that the groups are sums a person compares, and not days to read through.
func grouped(by transactions.By) bool {
	return by == transactions.ByCategory || by == transactions.ByShop || by == transactions.ByAccount
}

// baseGroups are the days, or the categories, shops or accounts, built once per sheet.
func (p *ledger) baseGroups(ctx context.Context, s sheet) []design.Group {
	by := s.look.by
	links := p.rowLinkers(s.look.table())
	days := &dayCache{}
	out := make([]design.Group, len(s.Groups))
	for i, group := range s.Groups {
		shown := design.Group{ID: group.ID, Title: groupTitle(ctx, group, s), Rows: p.rowsWith(ctx, s, group.Rows, links, days)}
		if grouped(by) {
			shown.Count = group.Count
			if apart[group.ID] == "" { // transfers and corrections count as nothing
				shown.Total = &s.Groups[i].Total
				shown.Signed = true
				switch {
				case group.Total.Amount.IsPositive():
					shown.Tone = design.Good
				case group.Total.Amount.IsNegative():
					shown.Tone = design.Bad
				}
			}
			// The largest stands open until a person chooses.
			shown.Folded = i > 0
			if group.Left > 0 {
				shown.More = p.whole(ctx, by, group, s)
			}
		}
		out[i] = shown
	}
	return out
}

func applyUnfolded(base []design.Group, unfolded []string) []design.Group {
	if unfolded == nil {
		return base
	}
	out := slices.Clone(base)
	for i := range out {
		out[i].Folded = !slices.Contains(unfolded, out[i].ID)
	}
	return out
}

// apart are the groups of what has no category and no shop because it needs none.
var apart = map[string]transactions.Flow{transactions.GroupTransfers: transactions.Moved, transactions.GroupCorrections: transactions.Correction}

func groupTitle(ctx context.Context, group transactions.Group, s sheet) string {
	switch {
	case apart[group.ID] != "":
		return i18n.T(ctx, "web.transactions.flow."+string(apart[group.ID]))
	case !group.Day.IsZero():
		return design.DayStarts(ctx, group.Day, s.Today)
	case group.Name != "":
		return group.Name
	case group.ID == transactions.GroupLater:
		return i18n.T(ctx, "web.transactions.group.later")
	case group.ID == transactions.GroupAll && s.look.flat():
		view := s.look.view()
		return i18n.T(ctx, "web.transactions.sorted."+sortWord(view.Sort, view.Down))
	case group.ID == transactions.GroupAll:
		return i18n.T(ctx, "web.transactions.by.amount")
	case s.look.by == transactions.ByShop:
		return i18n.T(ctx, "web.transactions.unnamed")
	case s.look.by == transactions.ByDay:
		return i18n.T(ctx, "web.transactions.group.noDay")
	}
	return i18n.T(ctx, "web.transactions.category.none")
}

// capital starts a day that stands on its own, such as "Today", with a capital letter.
func capital(text string) string {
	if text == "" {
		return ""
	}
	r, size := utf8.DecodeRuneInString(text)
	return string(unicode.ToUpper(r)) + text[size:]
}

// whole shows all of a group, by the filter that means the same.
func (p *ledger) whole(ctx context.Context, by transactions.By, group transactions.Group, s sheet) *widgets.Action {
	key := map[transactions.By]string{transactions.ByCategory: categoryKey, transactions.ByShop: shopKey, transactions.ByAccount: accountKey}[by]
	value := group.ID
	switch {
	case apart[group.ID] != "":
		key, value = flowKey, string(apart[group.ID])
	case by == transactions.ByShop && group.Name == "":
		return nil
	}
	label := kit.Msg("web.transactions.group.all", design.Count("count", group.Count))
	if group.OpenCount != group.Count {
		label = kit.Msg("web.transactions.group.everything", design.Named("name", groupTitle(ctx, group, s)))
	}
	return &widgets.Action{
		ID: "all", Label: label, Variant: kit.Ghost,
		OnClick: func() { p.show(map[string]string{key: value, byKey: ""}) },
	}
}

func (p *ledger) fold(id string, folded bool) {
	ids := p.unfolded.Peek()
	if s := p.data.Peek(); ids == nil && len(s.Groups) > 0 {
		ids = []string{s.Groups[0].ID}
	}
	ids = slices.DeleteFunc(slices.Clone(ids), func(other string) bool { return other == id })
	if !folded {
		ids = append(ids, id)
	}
	p.unfolded.Set(ids)
}

// pager turns the pages of the list that starts at top.
func (p *ledger) pager(ctx context.Context, s rx.Getter[sheet], top *h.ElRef) h.Node {
	return design.Pager(ctx, design.PagerOpts{
		Sizes: pageSizes, List: top,
		Shown: func(t *rx.Track) design.PageShown {
			s := s(t)
			return design.PageShown{Skipped: s.Skipped, Size: s.look.view().Limit, Count: s.Count}
		},
		OnPage: func(page int) { p.put(pageKey, strconv.Itoa(page)) },
		OnSize: func(size int) { p.show(map[string]string{showKey: strconv.Itoa(size), pageKey: ""}) },
	})
}

// fromTheFirstPage goes back to it when the list is another one: the second page of what a new filter finds
// is not what somebody asked for.
func (p *ledger) fromTheFirstPage(ctx context.Context) {
	list := func(t *rx.Track) (rest, page string) {
		now := p.look(t)
		if !strings.Contains(now.words, pageKey+"=") {
			return now.words, ""
		}
		words := now.values()
		page = words.Get(pageKey)
		words.Del(pageKey)
		return words.Encode(), page
	}
	before, at := list(rx.Untracked())
	rx.WatchSync(ctx, func(t *rx.Track) {
		rest, page := list(t)
		if rest != before && page == at && page != "" {
			rx.AfterCommit(ctx, func() { p.put(pageKey, "") })
		}
		before, at = rest, page
	})
}

// elsewhere offers what a search would find on other days.
func (p *ledger) elsewhere(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return h.If(func(t *rx.Track) bool { return s(t).Elsewhere > 0 }, func(ctx context.Context) h.Node {
		return h.Div(design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "everywhere"}, Label: p.everywhere(ctx, s), Variant: kit.Outline, OnClick: p.allDates}))
	})
}

func (p *ledger) everywhere(ctx context.Context, s rx.Getter[sheet]) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
		return i18n.T(ctx, "web.transactions.everywhere", design.Count("count", s(t).Elsewhere))
	})
}

func (p *ledger) allDates() {
	words := without(append(timeKeys, dayKey, pageKey)...)
	words[monthsKey] = allMonths
	p.show(words)
}

// review shows what needs a look, for the same account and person.
func (p *ledger) review() {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for _, key := range slices.Concat(verbs, seedKeys, []string{reviewKey}) {
		query.Del(key)
	}
	p.returnTo = query.Encode()
	words := without(append(timeKeys, viewKey, byKey, dayKey, pageKey)...)
	words[reviewKey] = string(transactions.AllWaiting)
	p.show(words)
}

// sorted lists what the app has given a category by itself, for the same account and person.
func (p *ledger) sorted() {
	words := without(append(timeKeys, viewKey, byKey, dayKey, pageKey)...)
	words[monthsKey], words[stateKey] = allMonths, string(transactions.Sorted)
	p.show(words)
}

// put changes one word of what the page shows.
func (p *ledger) put(key, value string) { p.show(map[string]string{key: value}) }

// show changes what the page shows: an empty value takes a word out of the address. The new address
// takes the place of the one before, so that Back leaves the page instead of walking through every
// change.
func (p *ledger) show(words map[string]string) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for key, value := range words {
		if value == "" {
			query.Del(key)
		} else {
			query.Set(key, value)
		}
	}
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithReplace(), router.WithScroll(false))
}
