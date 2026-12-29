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
		minText := rc.Query(t, r.Min)
		maxText := rc.Query(t, r.Max)
		if minText == "" && maxText == "" {
			return nil, nil
		}
		code := r.Currency(t)
		read := func(text string) *money.Money {
			if text == "" {
				return nil
			}
			amount, wrong := readAmount(text, code)
			if !wrong.Zero() || amount < 0 {
				return nil
			}
			return new(money.New(amount, code))
		}
		least, most := read(minText), read(maxText)
		if least != nil && most != nil && most.Amount < least.Amount {
			return most, least
		}
		return least, most
	}
}

// JoinWord joins several filter values into one URL word, escaping backslashes and commas so a
// value containing a comma stays one value while ordinary values like "a,b" stay plain.
func JoinWord(values []string) string {
	var b strings.Builder
	for _, value := range values {
		if value == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		for i := 0; i < len(value); i++ {
			if value[i] == '\\' || value[i] == ',' {
				b.WriteByte('\\')
			}
			b.WriteByte(value[i])
		}
	}
	return b.String()
}

// SplitWord returns what a word of the address with several values holds. Unescaped commas separate
// values, so old addresses such as "a,b" keep meaning two values; "\," and "\\" unescape to "," and "\".
func SplitWord(word string) []string {
	var out []string
	var cur strings.Builder
	for i := 0; i < len(word); i++ {
		if word[i] == '\\' && i+1 < len(word) && (word[i+1] == ',' || word[i+1] == '\\') {
			cur.WriteByte(word[i+1])
			i++
			continue
		}
		if word[i] == ',' {
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteByte(word[i])
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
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
	if f.HideChip != nil && f.HideChip(t) {
		return "", false
	}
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
		var chosen []string
		if f.Several {
			chosen = SplitWord(asked)
		}
		var names []string
		for _, option := range f.Options(t) {
			matched := option.Value == asked
			if f.Several {
				matched = slices.Contains(chosen, option.Value)
			}
			if matched {
				names = append(names, option.Label.Getter(ctx)(t))
			}
		}
		value = strings.Join(names, ", ")
	}
	if value == "" {
		if f.Range == nil && len(f.Options(t)) > 0 {
			return "", false
		}
		return f.Label.Getter(ctx)(t), true
	}
	name := f.Label.Getter(ctx)(t)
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
	choose := func(values []string) { SetWord(f.rc, filter.ID, JoinWord(values)) }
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
			return f.multiPick(ctx, filter, chosen, choose)
		}
		return kit.CheckboxGroup(ctx, kit.CheckboxGroupOpts{Common: common, Legend: filter.Label, Values: chosen, Options: filter.Options(rx.Untracked()), OnChange: choose})
	})
}

// multiPick renders a searchable Combobox with a chevron trigger (opening on tap/click on desktop
// and phone) paired with removable chips for the chosen values. Works around kit.MultiSelect
// lacking a click-to-open trigger in GoWebFrameWidgets.
func (f *filters) multiPick(ctx context.Context, filter Filter, chosen *rx.Signal[[]string], choose func([]string)) h.Node {
	picked := rx.New("")
	available := func(t *rx.Track) []kit.Option {
		selected := chosen.Get(t)
		var out []kit.Option
		for _, op := range filter.Options(t) {
			if !slices.Contains(selected, op.Value) {
				out = append(out, op)
			}
		}
		return out
	}
	labelFor := func(t *rx.Track, value string) string {
		for _, op := range filter.Options(t) {
			if op.Value == value {
				return op.Label.Getter(ctx)(t)
			}
		}
		return value
	}
	toggle := func(value string, add bool) {
		cur := slices.Clone(chosen.Peek())
		has := slices.Contains(cur, value)
		switch {
		case add && !has:
			cur = append(cur, value)
		case !add && has:
			cur = slices.DeleteFunc(cur, func(v string) bool { return v == value })
		default:
			return
		}
		chosen.Set(cur)
		choose(cur)
	}
	chips := h.If(func(t *rx.Track) bool { return len(chosen.Get(t)) > 0 }, func(ctx context.Context) h.Node {
		return chosenRow(h.ForSlice(chosen.Get, func(v string) string { return v }, func(a, b string) bool { return a == b },
			func(ctx context.Context, item rx.Read[string], _ rx.Read[int]) h.Node {
				v := item.Peek()
				return kit.Chip(ctx, kit.ChipOpts{Common: kit.Common{Size: kit.SizeSm},
					Label: kit.Fn(func(t *rx.Track) string { return labelFor(t, v) }), Removable: true,
					OnRemove: func() { toggle(v, false) }})
			}))
	})
	box := kit.Combobox(ctx, kit.ComboboxOpts{
		Common: kit.Common{ID: "filter-" + filter.ID}, Label: filter.Label, Value: picked, OptionsFn: available, Placeholder: kit.Msg("web.filter.any"),
		OnChange: func(value string) {
			if value != "" {
				toggle(value, true)
				picked.Set("")
			}
		},
	})
	return h.Div(amountsStyle.Sheet(), box, chips)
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
	field := func(word, label string, get func(amountPair) *money.Money, set func(*amountPair, *money.Money)) (plainField, h.Node) {
		ff := plainOf(nonNegativeAmountInput(model, widgets.Field{Name: word, Label: kit.Msg(label)}, get, set, code, kit.Msg("web.filter.negative")))
		return ff, fieldView(ctx, "filter-"+word, ff, nil)
	}
	fromField, fromNode := field(limits.Min, "web.filter.from", func(p amountPair) *money.Money { return p.Least }, func(p *amountPair, m *money.Money) { p.Least = m })
	toField, toNode := field(limits.Max, "web.filter.to", func(p amountPair) *money.Money { return p.Most }, func(p *amountPair, m *money.Money) { p.Most = m })
	if f.badAmounts != nil {
		rx.WatchSync(ctx, func(t *rx.Track) {
			bad := !fromField.Validate(fromField.Binding.Value.Get(t), nil).Zero() || !toField.Validate(toField.Binding.Value.Get(t), nil).Zero()
			f.badAmounts.Set(bad)
		})
		rx.OnCleanup(ctx, func() { f.badAmounts.Set(false) })
	}
	outOfOrder := h.If(func(t *rx.Track) bool {
		now := model.Value(t)
		return now.Least != nil && now.Most != nil && now.Most.Amount < now.Least.Amount
	}, func(ctx context.Context) h.Node {
		return Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Live: true, Text: kit.Msg("web.filter.order")})
	})
	return h.Div(amountsStyle.Sheet(), h.Role("group"), filter.Label.Attr(ctx, "aria-label"),
		h.Span(sectionTitleStyle.Sheet(), h.Aria("hidden", "true"), filter.Label.Node(ctx)),
		h.Div(twoFieldsStyle.Sheet(), fromNode, toNode),
		outOfOrder)
}

// putAmount writes an amount without commas, in the way every address does.
func putAmount(words url.Values, word string, amount *money.Money) {
	if amount == nil {
		words.Del(word)
		return
	}
	words.Set(word, money.FormatMinor(amount.Amount, currency.Decimals(amount.Currency)))
}
