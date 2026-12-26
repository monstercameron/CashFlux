// SPDX-License-Identifier: MIT

package goals

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// alwaysChoiceInput renders radios for up to four options and a dropdown with no empty placeholder
// for five or more.
func alwaysChoiceInput[T any](m *validate.TypedForm[T], field widgets.Field, get func(T) string, set func(*T, string), opts []kit.Option) widgets.FormField[T] {
	if len(opts) <= 4 {
		return design.ChoiceInput(m, field, get, set, opts)
	}
	field.Kind, field.Options = widgets.FieldSelect, opts
	return design.TextInput(m, field, get, set)
}

// outside is the choice for money that is in no account of the household.
const outside = "outside"

// accountOf is the id the kernel knows a choice by.
func accountOf(choice string) string {
	if choice == outside {
		return ""
	}
	return choice
}

// said is a sentence above a form.
func said(ctx context.Context, text kit.Text) func(context.Context) h.Node {
	return func(context.Context) h.Node { return h.P(ds.Prose, text.Node(ctx)) }
}

func stacked(ctx context.Context, items ...func(context.Context) h.Node) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapMD, Items: items})
}

// holderOptions are the accounts money can be in, each with what is free there.
func holderOptions(ctx context.Context, holders []goals.Holder) []kit.Option {
	out := make([]kit.Option, len(holders))
	for i, holder := range holders {
		out[i] = kit.Option{Value: holder.AccountID, Label: kit.Msg("web.goals.aside.option", with("account", holder.Account), with("amount", design.AmountText(holder.Free)))}
	}
	return out
}

func choiceOptions(choices []goals.Choice, first ...kit.Option) []kit.Option {
	for _, choice := range choices {
		first = append(first, kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name)})
	}
	return first
}

func holderOf(holders []goals.Holder, id string) goals.Holder {
	for _, holder := range holders {
		if holder.AccountID == id {
			return holder
		}
	}
	return goals.Holder{}
}

// currencyIn is the currency an amount in an account is typed in.
func currencyIn(g goals.Goal, accountID string) string {
	if holder := holderOf(g.Holders, accountID); holder.AccountID != "" {
		return holder.Free.Currency
	}
	return g.Form.Currency
}

// value is an amount that can be compared, for asking the kernel about it.
func value(amount *money.Money) money.Money {
	if amount == nil {
		return money.Money{}
	}
	return *amount
}

// outcome says what a change would do.
func outcome(o goals.Outcome) []design.Sentence {
	var out []design.Sentence
	month := design.Word("month", monthOf(o.Finish))
	switch {
	case o.Kind == goals.NoOutcome:
		return nil
	case o.TooMuch != nil && o.Kind != goals.Never: // the month it would be, if the money were there
		out = append(out, design.Say("web.goals.try.wanted", month))
	case o.Kind == goals.Sooner, o.Kind == goals.Later:
		out = append(out, design.Sentence{Key: "web.goals.try." + string(o.Kind), Count: o.Months, Plural: true, Parts: []design.Part{month}})
	default:
		out = append(out, design.Say("web.goals.try."+string(o.Kind), month))
	}
	if o.TooMuch != nil {
		out = append(out, design.Say("web.goals.try.tooMuch", amountPart("amount", o.TooMuch)))
	}
	return out
}
