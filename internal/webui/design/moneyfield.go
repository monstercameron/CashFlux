// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// MoneyFieldOpts parameterises MoneyField, an amount input with its currency symbol beside the box
// for inline lists that save when the field is left.
type MoneyFieldOpts struct {
	ID, Currency string
	Label        kit.Text // accessible name; not shown visually
	Value        rx.Getter[money.Money]
	ReadOnly     rx.Getter[bool]
	Refused      rx.Getter[string]
	EmptyError   kit.Text
	// Editing stays true while the field belongs to the person (typing, refused, or awaiting save).
	// When nil, MoneyField creates its own signal and clears it after valid OnCommit.
	Editing *rx.Signal[bool]
	// OnEdit runs while the person types, after clearing any prior refusal if text is readable.
	OnEdit func()
	// OnCommit runs when the field is left or Enter is pressed with a valid non-empty amount.
	OnCommit func(money.Money)
	// OnRefuse runs when the field is left empty or unreadable.
	OnRefuse func(string)
}

// MoneyField renders a text input with the currency sign before it, matching AmountInput and
// AmountRows visually while saving on commit and keeping invalid drafts intact.
func MoneyField(ctx context.Context, o MoneyFieldOpts) h.Node {
	text := rx.New(writeAmount(o.Value(rx.Untracked()).Amount, o.Currency))
	wrong := rx.New("")
	editing := o.Editing
	if editing == nil {
		editing = rx.New(false)
	}
	rx.WatchSync(ctx, func(t *rx.Track) {
		val := o.Value(t)
		if !editing.Get(t) {
			text.Set(writeAmount(val.Amount, o.Currency))
		}
	})
	errorText := func(t *rx.Track) string {
		if w := wrong.Get(t); w != "" {
			return w
		}
		if o.Refused != nil {
			return o.Refused(t)
		}
		return ""
	}
	return kit.TextField(ctx, kit.TextFieldOpts{
		Common: kit.Common{
			ID:        o.ID,
			AriaLabel: o.Label,
			Disabled:  o.ReadOnly,
			Description: kit.Fn(func(t *rx.Track) string {
				if raw := text.Get(t); editing.Get(t) {
					return amountNote(raw, o.Currency).Resolve(ctx)
				}
				return ""
			}),
		},
		Value:        text,
		Prefix:       kit.Lit(currency.Symbol(o.Currency)),
		InputMode:    "decimal",
		Autocomplete: "off",
		NoSpellcheck: true,
		Invalid:      func(t *rx.Track) bool { return errorText(t) != "" },
		Error:        kit.Fn(errorText),
		OnInput: func(raw string) {
			editing.Set(true)
			text.Set(raw)
			if o.OnEdit != nil {
				o.OnEdit()
			}
			if strings.TrimSpace(raw) == "" {
				msg := o.EmptyError.Resolve(ctx)
				wrong.Set(msg)
				return
			}
			wrong.Set("")
		},
		OnChange: func(raw string) {
			minor, bad := readAmount(raw, o.Currency)
			empty := strings.TrimSpace(raw) == ""
			if empty {
				bad = o.EmptyError
			}
			if empty || !bad.Zero() {
				msg := bad.Resolve(ctx)
				wrong.Set(msg)
				if o.OnRefuse != nil {
					o.OnRefuse(msg)
				}
				return
			}
			wrong.Set("")
			if o.Editing == nil {
				text.Set(writeAmount(minor, o.Currency))
				editing.Set(false)
			}
			if o.OnCommit != nil {
				o.OnCommit(money.New(minor, o.Currency))
			}
		},
	})
}

// amountNote is commaNote for an amount.
func amountNote(text, code string) kit.Text {
	amount, wrong := readAmount(text, code)
	if !wrong.Zero() || !strings.Contains(text, ",") {
		return kit.Text{}
	}
	return commaNote(text, writeAmount(amount, code), currency.Decimals(code))
}

// AmountListStyle returns the shared list style used by AmountRows.
func AmountListStyle() h.Item { return amountRowsStyle.Sheet() }

// AmountLineStyle returns the shared two-column row style used by AmountRows.
func AmountLineStyle() h.Item { return amountRowStyle.Sheet() }

// AmountHead renders the optional two-column header above an inline amount list.
func AmountHead(ctx context.Context, left, right kit.Text) h.Node {
	return h.Div(amountHeadStyle.Sheet(), h.Aria("hidden", "true"),
		h.Span(left.Node(ctx)),
		h.Span(amountHeadEndStyle.Sheet(), right.Node(ctx)))
}
