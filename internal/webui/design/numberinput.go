// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"errors"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// AmountInput returns a form field for an amount of money. An empty field is nil, which is not the
// same as zero. currency names the currency of the record as it stands, so the field follows a
// currency chosen in the same form: what was typed stays and is read again in the new one.
func AmountInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) *money.Money, set func(*T, *money.Money), currencyOf func(T) string) widgets.FormField[T] {
	return numberInput(model, field, get, set, amounts(model, currencyOf))
}

// AccountAmountInput is AmountInput for an amount in the currency of an account that the form chooses. When an
// account in another currency is chosen the field is emptied and says why: $57.01 is not €57.01. AmountInput is for
// a currency that the person chooses by itself, which says what the number was meant to be.
func AccountAmountInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) *money.Money, set func(*T, *money.Money), currencyOf func(T) string) widgets.FormField[T] {
	written := amounts(model, currencyOf)
	written.ofAccount = true
	return numberInput(model, field, get, set, written)
}

// amounts is how money is written in the currency of a record.
func amounts[T any](model *validate.TypedForm[T], currencyOf func(T) string) notation[money.Money] {
	return notation[money.Money]{
		read: func(text string) (*money.Money, kit.Text) {
			code := currencyOf(model.Peek())
			amount, wrong := readAmount(text, code)
			return new(money.New(amount, code)), wrong
		},
		write: func(m money.Money) string { return writeAmount(m.Amount, m.Currency) }, places: func() int { return currency.Decimals(currencyOf(model.Peek())) }, keypad: "decimal",
		unit: func(t *rx.Track) string { return currency.Symbol(currencyOf(model.Value(t))) },
	}
}

// nonNegativeAmountInput is AmountInput refusing negative amounts with msg.
func nonNegativeAmountInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) *money.Money, set func(*T, *money.Money), currencyOf func(T) string, msg kit.Text) widgets.FormField[T] {
	n := amounts(model, currencyOf)
	base := n.read
	n.read = func(text string) (*money.Money, kit.Text) {
		val, wrong := base(text)
		if wrong.Zero() && val != nil && val.Amount < 0 {
			return nil, msg
		}
		return val, wrong
	}
	return numberInput(model, field, get, set, n)
}

// NumberInput returns a form field for a whole number. An empty field is nil.
func NumberInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) *int, set func(*T, *int)) widgets.FormField[T] {
	return numberInput(model, field, get, set, wholeNumbers(readWhole, writeWhole, 0, "numeric", kit.Text{}))
}

// PercentInput returns a form field for a percentage, kept in hundredths of a percent: "4.25" is
// 425. An empty field is nil.
func PercentInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) *int, set func(*T, *int)) widgets.FormField[T] {
	return numberInput(model, field, get, set, wholeNumbers(readPercent, writePercent, 2, "decimal", kit.Lit("%")))
}

// notation is how a kind of number is written in a field.
type notation[V any] struct {
	read   func(text string) (*V, kit.Text)
	write  func(V) string
	places func() int        // how many decimals a number can have
	keypad string            // of a phone: "numeric" or "decimal"
	unit   rx.Getter[string] // shown before the number; it may change with the record
	suffix kit.Text
	unseen bool // the label is only read out, because the words beside the field say it
	// ofAccount says that another unit is another account, and not another word for the same number.
	ofAccount bool
}

func wholeNumbers(read func(string) (int64, kit.Text), write func(int64) string, places int, keypad string, suffix kit.Text) notation[int] {
	return notation[int]{
		read: func(text string) (*int, kit.Text) {
			number, wrong := read(text)
			return new(int(number)), wrong
		},
		write: func(number int) string { return write(int64(number)) }, places: func() int { return places }, keypad: keypad, suffix: suffix,
	}
}

// errUnread stops an unreadable number from reaching the record. The person never sees it: the
// field's Validate says what is wrong, in words that can be translated.
var errUnread = errors.New("the number cannot be read")

func numberInput[T any, V comparable](model *validate.TypedForm[T], field widgets.Field, get func(T) *V, set func(*T, *V), n notation[V]) widgets.FormField[T] {
	read := func(text string) (*V, kit.Text) {
		if strings.TrimSpace(text) == "" {
			return nil, kit.Text{}
		}
		return n.read(text)
	}
	write := func(value *V) string {
		if value == nil {
			return ""
		}
		return n.write(*value)
	}
	typed := validate.RegisterFieldEqual(model, field.Name, rx.NewLens(get, set), func(a, b *V) bool {
		return a == b || a != nil && b != nil && *a == *b
	})
	binding := widgets.BindTypedField(typed.StringAdapter(func(text string) (*V, error) {
		value, wrong := read(text)
		if !wrong.Zero() {
			return nil, errUnread
		}
		return value, nil
	}, write))
	drawn := numberField{Field: field, places: n.places, keypad: n.keypad, unit: n.unit, suffix: n.suffix, unseen: n.unseen, ofAccount: n.ofAccount, tidy: func(text string) (string, kit.Text) {
		value, wrong := read(text)
		if !wrong.Zero() {
			return "", wrong
		}
		return write(value), kit.Text{}
	}}
	return widgets.FormField[T]{Field: drawn.complete(), Binding: binding}
}

// numberField is how a number is drawn, whatever its kind and its record are.
type numberField struct {
	widgets.Field
	// tidy writes a number that was typed the way the app does, or says what is wrong with it.
	tidy   func(text string) (string, kit.Text)
	places func() int
	keypad string
	unit   rx.Getter[string]
	suffix kit.Text
	unseen bool
	// ofAccount empties the field when the unit changes.
	ofAccount bool
	// wrong is what the field says about its text by itself, until something is typed or the unit changes: why
	// the number cannot be read, or why the field is empty again.
	wrong *rx.Signal[kit.Text]
	// typed says that somebody typed in the field, so that nothing is said about what the app wrote there.
	typed *rx.Signal[bool]
}

func (n numberField) complete() widgets.Field {
	field, reread := n.Field, func(context.Context, widgets.FieldBinding) {}
	n.wrong, n.typed = rx.NewEqual(kit.Text{}, nil), rx.New(false)
	switch {
	case n.unit != nil && n.ofAccount:
		reread = n.emptyWith(n.unit)
	case n.unit != nil:
		reread = n.rereadWith(n.unit) // from now on, not only while the field is on screen
	}
	field.Validate = func(text string, values func(string) string) kit.Text {
		if _, wrong := n.tidy(text); !wrong.Zero() || n.Validate == nil {
			return wrong
		}
		return n.Validate(text, values)
	}
	field.Render = func(ctx context.Context, b widgets.FieldBinding) h.Node {
		if !isReading(ctx) {
			reread(ctx, b)
		}
		return n.draw(ctx, b)
	}
	return field
}

func (n numberField) draw(ctx context.Context, b widgets.FieldBinding) h.Node {
	prefix := kit.Text{}
	if n.unit != nil {
		prefix = kit.Fn(n.unit)
	}
	if isReading(ctx) {
		return h.T(withUnit(ctx, prefix.Resolve(ctx), b.Value.Peek(), n.suffix))
	}
	common, label := controlOf(b), b.Label
	common.Description = kit.Fn(func(t *rx.Track) string { return firstOf(n.note(t, b), b.Help).Getter(ctx)(t) })
	if n.unseen {
		common.AriaLabel, label = label, kit.Text{}
	}
	return kit.TextField(ctx, kit.TextFieldOpts{
		Common: common, Label: label, Placeholder: n.Placeholder, Required: n.Required,
		Value: mirror(ctx, b.Value), Prefix: prefix, Suffix: n.suffix, InputMode: n.keypad, Autocomplete: "off", NoSpellcheck: true,
		Invalid: func(t *rx.Track) bool { return !b.Error(t).Zero() || !n.wrong.Get(t).Zero() },
		Error:   kit.Fn(func(t *rx.Track) string { return n.shownError(ctx, t, b).Getter(ctx)(t) }),
		OnInput: func(text string) { n.wrong.Set(kit.Text{}); n.typed.Set(true); b.Set(text) },
		OnChange: func(text string) {
			tidied, why := n.tidy(text)
			if n.wrong.Set(why); why.Zero() {
				b.Set(tidied)
			} else {
				b.Set(text)
			}
		},
	})
}

// note says how the comma in what somebody typed is read.
func (n numberField) note(t *rx.Track, b widgets.FieldBinding) kit.Text {
	text := b.Value.Get(t)
	if !n.typed.Get(t) || !strings.Contains(text, ",") {
		return kit.Text{}
	}
	as, wrong := n.tidy(text)
	if !wrong.Zero() {
		return kit.Text{}
	}
	return commaNote(text, as, n.places())
}

// shownError hides the internal errUnread sentinel behind the field's localized message.
func (n numberField) shownError(ctx context.Context, t *rx.Track, b widgets.FieldBinding) kit.Text {
	if why := n.wrong.Get(t); !why.Zero() {
		return why
	}
	errText := b.Error(t)
	if errText.Zero() {
		return kit.Text{}
	}
	if errText.Getter(ctx)(t) == errUnread.Error() {
		if _, why := n.tidy(b.Value.Get(t)); !why.Zero() {
			return why
		}
		return kit.Msg("web.form.number", example(2))
	}
	return errText
}

// rereadWith reads a field again when its unit changes, because "12.50" is an amount in dollars but
// not in yen. Zeros after the point go, so that changing the currency of $20.00 just works. The
// unit may also change while the field is not on screen.
func (n numberField) rereadWith(unit rx.Getter[string]) func(context.Context, widgets.FieldBinding) {
	before := unit(rx.Untracked())
	return func(ctx context.Context, b widgets.FieldBinding) {
		rx.WatchSync(ctx, func(t *rx.Track) {
			after := unit(t)
			if after == before {
				return
			}
			before = after
			text := b.Value.Peek()
			if whole, fraction, _ := strings.Cut(text, "."); strings.Trim(fraction, "0") == "" {
				text = whole
			}
			n.wrong.Set(kit.Text{})
			b.Set(text)
		})
	}
}

// emptyWith empties a field when its unit becomes another one. Choosing the first account is no change.
func (n numberField) emptyWith(unit rx.Getter[string]) func(context.Context, widgets.FieldBinding) {
	before := unit(rx.Untracked())
	return func(ctx context.Context, b widgets.FieldBinding) {
		rx.WatchSync(ctx, func(t *rx.Track) {
			after := unit(t)
			if after == "" || after == before {
				return
			}
			was := before
			before = after
			if text := strings.TrimSpace(b.Value.Peek()); was == "" || text == "" {
				return
			}
			b.Set("")
			n.wrong.Set(kit.Msg("web.form.otherMoney", i18n.Str("currency", after)))
		})
	}
}

// mirror gives a control a signal of its own that follows the form's value.
func mirror(ctx context.Context, value rx.Read[string]) *rx.Signal[string] {
	out := rx.New(value.Peek())
	rx.WatchSync(ctx, func(t *rx.Track) { out.Set(value.Get(t)) })
	return out
}

// controlOf is what the form tells a control that draws itself.
func controlOf(b widgets.FieldBinding) kit.Common {
	return kit.Common{ID: b.ID, Disabled: b.Disabled, Description: b.Help, Attrs: []h.Item{h.Ref(b.Ref)}}
}

func firstOf(texts ...kit.Text) kit.Text {
	for _, text := range texts {
		if !text.Zero() {
			return text
		}
	}
	return kit.Text{}
}
