// SPDX-License-Identifier: MIT

package stopgap

import (
	"context"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/amountmath"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// CalcFieldOpts parameterises CalcField.
type CalcFieldOpts struct {
	kit.Common
	Label    kit.Text
	Value    *rx.Signal[int64] // minor units
	Decimals int               // of the currency: 2 for dollars, 0 for yen
	Symbol   kit.Text          // shown before the amount
	Required bool
	ReadOnly rx.Getter[bool]
	Error    kit.Text // shown after an entry that is neither an amount nor a sum
	OnChange func(int64)
}

// CalcField is an amount field that also does sums. Typing "12+8.50" shows the
// answer under the field; Enter or leaving the field replaces the sum with it.
// An entry it cannot read stays as typed and never changes Value. Like
// amountmath.EvalAmount, a sum below zero is not an amount.
//
// Stands in for monstercameron/GoWebFrameWidgets#187.
func CalcField(ctx context.Context, o CalcFieldOpts) h.Node {
	value := o.Value
	if value == nil {
		value = rx.New(int64(0))
	}
	show := func(minor int64) string { return money.FormatMinor(minor, o.Decimals) }
	draft := rx.New(show(value.Peek()))
	bad := rx.New(false)
	rx.WatchSync(ctx, func(t *rx.Track) {
		minor := value.Get(t)
		if got, ok := readAmount(draft.Peek(), o.Decimals); !ok || got != minor {
			draft.Set(show(minor))
			bad.Set(false)
		}
	})
	id := o.ElementID(ctx, "calc")
	common := o.Common
	common.ID = id
	common.Attrs = append(append([]h.Item{}, o.Attrs...), h.Aria("autocomplete", "none"))
	field := kit.TextField(ctx, kit.TextFieldOpts{
		Common: common, Label: o.Label, Prefix: o.Symbol, Value: draft, Required: o.Required, ReadOnly: o.ReadOnly,
		// The decimal keypad has no operators, so phones get the full keyboard.
		InputMode: "text", Autocomplete: "off", NoSpellcheck: true,
		Invalid: bad.Get, Error: o.Error,
		OnInput: func(string) { bad.Set(false) },
		OnChange: func(s string) {
			if strings.TrimSpace(s) == "" && !o.Required {
				s = "0"
			}
			minor, ok := readAmount(s, o.Decimals)
			bad.Set(!ok)
			if !ok {
				return
			}
			value.Set(minor)
			draft.Set(show(minor))
			if o.OnChange != nil {
				o.OnChange(minor)
			}
		},
	})
	answer := func(t *rx.Track) string {
		s := draft.Get(t)
		if _, isSum := amountmath.EvalAmount(s); !isSum {
			return ""
		}
		minor, ok := readAmount(s, o.Decimals)
		if !ok {
			return ""
		}
		return "= " + money.Group(show(minor))
	}
	return h.Div(ds.ColTight, field, h.Div(ds.Muted, h.ID(id+"-answer"), h.Aria("live", "polite"), h.Text(answer)))
}

// readAmount reads an amount or a sum into minor units.
func readAmount(s string, decimals int) (int64, bool) {
	if v, ok := amountmath.EvalAmount(s); ok {
		// Format rounds to the currency's precision; ParseMinor then rejects an
		// answer too large to store.
		minor, err := money.ParseMinor(strconv.FormatFloat(v, 'f', decimals, 64), decimals)
		return minor, err == nil
	}
	minor, err := money.ParseMinor(strings.ReplaceAll(s, ",", ""), decimals)
	return minor, err == nil
}
