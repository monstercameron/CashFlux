// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// AmountRange is a filter by amount. Min and Max are its words in the address, such as "min" and
// "max"; either may be missing there.
type AmountRange struct {
	Min, Max string
	Currency rx.Getter[string]
}

// amountPair is the smallest and the largest amount to show. nil is no limit.
type amountPair struct{ Least, Most *money.Money }

// Of reads the smallest and the largest amount from the address, for a query, also when they were typed
// the other way round. nil is no limit.
func (r AmountRange) Of(rc *router.Context) func(*rx.Track) (least, most *money.Money) {
	return func(t *rx.Track) (*money.Money, *money.Money) {
		code := r.Currency(t)
		read := func(word string) *money.Money {
			text := rc.Query(t, word)
			amount, wrong := readAmount(text, code)
			if text == "" || !wrong.Zero() {
				return nil
			}
			return new(money.New(amount, code))
		}
		least, most := read(r.Min), read(r.Max)
		if least != nil && most != nil && most.Amount < least.Amount {
			return most, least
		}
		return least, most
	}
}

// SplitWord returns what a word of the address with several values holds.
func SplitWord(word string) []string {
	return strings.FieldsFunc(word, func(r rune) bool { return r == ',' })
}

// words are the words of the address a filter has.
func (f Filter) words() []string {
	if f.Range != nil {
		return []string{f.Range.Min, f.Range.Max}
	}
	return []string{f.ID}
}

// says is the text of the chip, and whether the filter is on.
func (f Filter) says(ctx context.Context, t *rx.Track, rc *router.Context) (string, bool) {
	name := f.Label.Getter(ctx)(t)
	value := ""
	if f.Range != nil {
		least, most := f.Range.Of(rc)(t)
		if least == nil && most == nil {
			return "", false
		}
		value = amountsText(ctx, least, most)
	} else {
		asked := rc.Query(t, f.ID)
		if asked == "" {
			return "", false
		}
		chosen := []string{asked}
		if f.Several {
			chosen = SplitWord(asked)
		}
		var names []string
		for _, option := range f.Options(t) {
			if slices.Contains(chosen, option.Value) {
				names = append(names, option.Label.Getter(ctx)(t))
			}
		}
		value = strings.Join(names, ", ")
	}
	if value == "" { // the options are not there yet, or somebody removed the chosen one
		return name, true
	}
	return i18n.T(ctx, "web.filter.chip", i18n.Str("filter", name), i18n.Str("value", value)), true
}

func amountsText(ctx context.Context, least, most *money.Money) string {
	switch {
	case most == nil:
		return i18n.T(ctx, "web.filter.least", i18n.Str("amount", AmountText(*least)))
	case least == nil:
		return i18n.T(ctx, "web.filter.most", i18n.Str("amount", AmountText(*most)))
	}
	return i18n.T(ctx, "web.filter.between", i18n.Str("from", AmountText(*least)), i18n.Str("to", AmountText(*most)))
}

// several chooses any number of options.
func (f *filters) several(ctx context.Context, filter Filter) h.Node {
	asked := func(t *rx.Track) []string { return SplitWord(f.rc.Query(t, filter.ID)) }
	chosen := kit.NewList(asked(rx.Untracked())...)
	rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(asked(t)) })
	choose := func(values []string) { setWord(f.rc, filter.ID, strings.Join(values, ",")) }
	common := kit.Common{ID: "filter-" + filter.ID}
	// A few are drawn as boxes to tick, and anew when they become others.
	few := func(t *rx.Track) string {
		options := filter.Options(t)
		if len(options) > fewOptions {
			return ""
		}
		var shape strings.Builder
		for _, option := range options {
			shape.WriteString(option.Value + "=" + option.Label.Getter(ctx)(t) + "\n")
		}
		return shape.String()
	}
	return h.Key(few, func(ctx context.Context, few string) h.Node {
		if few == "" {
			return kit.MultiSelect(ctx, kit.MultiSelectOpts{Common: common, Label: filter.Label, Values: chosen, OptionsFn: filter.Options, OnChange: choose, Placeholder: kit.Msg("web.filter.any"), NoBatch: true})
		}
		return kit.CheckboxGroup(ctx, kit.CheckboxGroupOpts{Common: common, Legend: filter.Label, Values: chosen, Options: filter.Options(rx.Untracked()), OnChange: choose})
	})
}

var (
	amountsStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; gap: var(--fw-space-xs); min-width: 0"))
	}}
	twoFieldsStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); align-items: start; gap: var(--fw-space-sm)"))
	}}
)

// amounts asks for the smallest and the largest amount.
func (f *filters) amounts(ctx context.Context, filter Filter) h.Node {
	limits := filter.Range
	least, most := limits.Of(f.rc)(rx.Untracked())
	model := validate.NewTypedFormEqual(ctx, amountPair{least, most}, func(a, b amountPair) bool {
		return sameAmount(a.Least, b.Least) && sameAmount(a.Most, b.Most)
	})
	first := true
	rx.WatchSync(ctx, func(t *rx.Track) {
		if now := model.Value(t); !first {
			rewrite(f.rc, func(words url.Values) {
				putAmount(words, limits.Min, now.Least)
				putAmount(words, limits.Max, now.Most)
			})
		}
		first = false
	})
	code := func(amountPair) string { return limits.Currency(rx.Untracked()) }
	field := func(word, label string, get func(amountPair) *money.Money, set func(*amountPair, *money.Money)) h.Node {
		return fieldView(ctx, "filter-"+word, plainOf(AmountInput(model, widgets.Field{Name: word, Label: kit.Msg(label)}, get, set, code)), nil)
	}
	return h.Div(amountsStyle.Sheet(), h.Role("group"), filter.Label.Attr(ctx, "aria-label"),
		h.Span(sectionTitleStyle.Sheet(), h.Aria("hidden", "true"), filter.Label.Node(ctx)),
		h.Div(twoFieldsStyle.Sheet(),
			field(limits.Min, "web.filter.from", func(p amountPair) *money.Money { return p.Least }, func(p *amountPair, m *money.Money) { p.Least = m }),
			field(limits.Max, "web.filter.to", func(p amountPair) *money.Money { return p.Most }, func(p *amountPair, m *money.Money) { p.Most = m })))
}

// putAmount writes an amount without commas, in the way every address does.
func putAmount(words url.Values, word string, amount *money.Money) {
	if amount == nil {
		words.Del(word)
		return
	}
	words.Set(word, money.FormatMinor(amount.Amount, currency.Decimals(amount.Currency)))
}
