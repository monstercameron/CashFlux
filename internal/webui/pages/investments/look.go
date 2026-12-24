// SPDX-License-Identifier: MIT

package investments

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address besides the shared ones.
const (
	accountKey = "account"
	groupKey   = "group"
	monthsKey  = "months"
	viewKey    = "view"
	byKey      = "by"
	splitKey   = "split"

	allTime   = "all"
	comparing = "compare"
	byGain    = "gain"
)

// usualMonths is the time shown when the address does not say.
const usualMonths = 12

func monthsWord(months int) string {
	if months == investments.AllTime {
		return allTime
	}
	return strconv.Itoa(months)
}

func monthsOf(word string) int {
	for _, months := range investments.Windows() {
		if monthsWord(months) == word {
			return months
		}
	}
	return usualMonths
}

// viewAt is what the address asks for. Of two filters only the narrower one counts.
func viewAt(rc *router.Context) rx.Getter[investments.View] {
	return func(t *rx.Track) investments.View {
		view := investments.View{Months: monthsOf(rc.Query(t, monthsKey))}
		account, group, member := rc.Query(t, accountKey), rc.Query(t, groupKey), rc.Query(t, design.MemberKey)
		switch {
		case account != "":
			view.AccountID = account
		case group != "":
			view.GroupID = group
		case member != "":
			view.MemberID = member
		}
		return view
	}
}

// is reports whether a word of the address has a value.
func (p *page) is(key, value string) rx.Getter[bool] {
	return func(t *rx.Track) bool { return p.rc.Query(t, key) == value }
}

// put changes what the page shows. The new address takes the place of the one before, so that Back
// leaves the page instead of walking through every change.
func (p *page) put(key, value string) {
	p.rc.SetQuery(key, value, router.WithReplace(), router.WithScroll(false))
}

// scope chooses whose investments, or which, the page is about. It is one list, because a person
// looks at one of these at a time.
func (p *page) scope(ctx context.Context) h.Node {
	options := func(t *rx.Track) []kit.Option {
		s, _ := p.data.Get(t)
		return scopeOptions(s.Scopes)
	}
	return h.If(func(t *rx.Track) bool { return !p.phone(t) && len(options(t)) > 2 }, func(ctx context.Context) h.Node {
		chosen := rx.New("")
		rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(p.shown(t)) })
		return kit.Select(ctx, kit.SelectOpts{
			Common: kit.Common{ID: "show", AriaLabel: kit.Msg("web.investments.show")}, Value: chosen, OptionsFn: options, OnChange: p.choose,
		})
	})
}

// shown is the choice the address asks for, "" for everything.
func (p *page) shown(t *rx.Track) string {
	switch v := viewAt(p.rc)(t); {
	case v.AccountID != "":
		return scopeWord(accountKey, v.AccountID)
	case v.GroupID != "":
		return scopeWord(groupKey, v.GroupID)
	case v.MemberID != "":
		return scopeWord(design.MemberKey, v.MemberID)
	}
	return ""
}

// scopeEntries are the choices of the filter as entries of a menu.
func (p *page) scopeEntries(options []kit.Option) []widgets.MenuEntry {
	out := make([]widgets.MenuEntry, len(options))
	for i, option := range options {
		out[i] = widgets.MenuEntry{
			ID: "show-" + option.Value, Label: option.Label, Radio: true, OnSelect: func() { p.choose(option.Value) },
			Checked: func(t *rx.Track) bool { return p.shown(t) == option.Value },
		}
	}
	return out
}

func scopeWord(key, id string) string { return key + ":" + id }

func scopeOptions(scopes investments.Scopes) []kit.Option {
	out := []kit.Option{{Label: kit.Msg("web.investments.show.all")}}
	add := func(key, heading string, choices []investments.Choice) {
		for _, choice := range choices {
			label := kit.Lit(choice.Name)
			if choice.Name == "" {
				label = kit.Msg("web.investments.show.household")
			}
			out = append(out, kit.Option{Value: scopeWord(key, choice.ID), Label: label, Group: kit.Msg("web.investments.show." + heading)})
		}
	}
	add(design.MemberKey, "people", scopes.Members)
	add(groupKey, "groups", scopes.Groups)
	add(accountKey, "accounts", scopes.Accounts)
	return out
}

func (p *page) choose(word string) {
	key, id, _ := strings.Cut(word, ":")
	for _, other := range []string{accountKey, groupKey, design.MemberKey} {
		if other != key && p.rc.Query(rx.Untracked(), other) != "" {
			p.put(other, "")
		}
	}
	if key != "" {
		p.put(key, id)
	}
}

// months chooses how far back the chart goes. On a phone the choices do not fit side by side, and a
// list keeps their words whole.
func (p *page) months(ctx context.Context) h.Node {
	chosen := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(monthsWord(monthsOf(p.rc.Query(t, monthsKey)))) })
	var options []kit.Option
	for _, months := range investments.Windows() {
		word := monthsWord(months)
		options = append(options, kit.Option{Value: word, Label: kit.Msg("web.investments.months." + word)})
	}
	choose := func(word string) { p.put(monthsKey, word) }
	return h.IfElse(p.phone, func(ctx context.Context) h.Node {
		return kit.Select(ctx, kit.SelectOpts{
			Common: kit.Common{ID: "months", Size: kit.SizeSm, AriaLabel: kit.Msg("web.investments.months")}, Value: chosen, Options: options, OnChange: choose,
		})
	}, func(ctx context.Context) h.Node {
		return design.Segmented(ctx, kit.SegmentedOpts{
			Common: kit.Common{ID: "months", Size: kit.SizeSm}, Label: kit.Msg("web.investments.months"), Value: chosen, Options: options, OnChange: choose,
		})
	})
}

// way is one of the ways to look at the same figures.
type way struct {
	word  string // in the address; empty for the first
	label kit.Text
}

// segmented switches between ways to look at the same figures.
func (p *page) segmented(ctx context.Context, key, label string, ways ...way) h.Node {
	chosen := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) {
		chosen.Set(ways[0].word)
		for _, w := range ways {
			if p.is(key, w.word)(t) {
				chosen.Set(w.word)
			}
		}
	})
	options := make([]kit.Option, len(ways))
	for i, w := range ways {
		options[i] = kit.Option{Value: w.word, Label: w.label}
	}
	return design.Segmented(ctx, kit.SegmentedOpts{
		Common: kit.Common{ID: key, Size: kit.SizeSm}, Label: kit.Msg(label), Value: chosen, Options: options,
		OnChange: func(word string) { p.put(key, word) },
	})
}

// sideBySide puts controls side by side as long as there is room.
func sideBySide(ctx context.Context, items ...func(context.Context) h.Node) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, AlignItems: widgets.AlignItemsCenter, Items: items})
}

func openAddress(id string) string { return "?" + design.OpenKey + "=" + url.QueryEscape(id) }

// The addresses this page sends people to.
const (
	accountsPage    = "/accounts"
	confirmBalances = "/accounts?open=confirm"
	currencyRates   = "/settings?view=currencies"
	taxReport       = "/reports?view=tax"
)

func pageOf(path, key, id string) string { return path + "?" + key + "=" + url.QueryEscape(id) }
