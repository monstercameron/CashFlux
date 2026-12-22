// SPDX-License-Identifier: MIT

package transactions

import (
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// filters are the choices of the filter drawer. What only a link asks for, such as one shop, is
// among them while it is on, so that a person sees why the list is short and can take it off.
func (p *ledger) filters() []design.Filter {
	choices := func(id string, extra string, pick func(transactions.Choices) []transactions.Choice) design.Filter {
		return design.Filter{ID: id, Label: kit.Msg("web.transactions." + id), Options: design.Field(p.data, func(s sheet) []kit.Option {
			out := []kit.Option{{Label: kit.Msg("web.transactions.any")}}
			if extra != "" {
				out = append(out, kit.Option{Value: transactions.None, Label: kit.Msg(extra)})
			}
			for _, choice := range pick(s.Choices) {
				out = append(out, kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name)})
			}
			return out
		})}
	}
	words := func(id, prefix string, values func(transactions.Choices) []string) design.Filter {
		return design.Filter{ID: id, Label: kit.Msg("web.transactions." + id), Options: design.Field(p.data, func(s sheet) []kit.Option {
			out := []kit.Option{{Label: kit.Msg("web.transactions.any")}}
			for _, value := range values(s.Choices) {
				out = append(out, kit.Option{Value: value, Label: kit.Msg(prefix + value)})
			}
			return out
		})}
	}
	out := []design.Filter{
		{ID: monthsKey, Label: kit.Msg("web.transactions.time"), Options: rx.Const([]kit.Option{
			{Label: kit.Msg("web.transactions.time.month")},
			{Value: "3", Label: kit.Msg("web.transactions.time.several", i18n.Int("count", 3))},
			{Value: "12", Label: kit.Msg("web.transactions.time.several", i18n.Int("count", 12))},
			{Value: allMonths, Label: kit.Msg("web.transactions.time.all")},
		})},
		choices(categoryKey, "web.transactions.category.none", func(c transactions.Choices) []transactions.Choice { return c.Categories }),
		choices(accountKey, "", func(c transactions.Choices) []transactions.Choice { return c.Accounts }),
		choices(design.MemberKey, "web.transactions.member.none", func(c transactions.Choices) []transactions.Choice { return c.Members }),
		words(flowKey, "web.transactions.flow.", func(transactions.Choices) []string { return textsOf(flows) }),
		words(stateKey, "web.transactions.state.", func(transactions.Choices) []string { return textsOf(states) }),
		{ID: tagKey, Label: kit.Msg("web.transactions.tag"), Options: design.Field(p.data, func(s sheet) []kit.Option {
			out := []kit.Option{{Label: kit.Msg("web.transactions.any")}}
			for _, tag := range s.Choices.Tags {
				out = append(out, kit.Option{Value: tag, Label: kit.Lit(tag)})
			}
			return out
		})},
		choices(budgetKey, "", func(c transactions.Choices) []transactions.Choice { return c.Budgets }),
		choices(eventKey, "", func(c transactions.Choices) []transactions.Choice { return c.Events }),
		choices(bankKey, "", func(c transactions.Choices) []transactions.Choice { return c.Banks }),
		words(kindKey, "web.kind.", func(c transactions.Choices) []string { return textsOf(c.Kinds) }),
		words(sourceKey, "web.transactions.source.", func(c transactions.Choices) []string { return textsOf(c.Sources) }),
	}
	for _, key := range []string{shopKey, documentKey} {
		if value := p.rc.PeekQuery(key); value != "" {
			label := kit.Lit(value)
			if key == documentKey {
				label = kit.Msg("web.transactions.document.one")
			}
			out = append(out, design.Filter{ID: key, Label: kit.Msg("web.transactions." + key), Options: rx.Const([]kit.Option{{Label: kit.Msg("web.transactions.any")}, {Value: value, Label: label}})})
		}
	}
	return slices.Clip(out)
}

func textsOf[T ~string](values []T) []string {
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = string(value)
	}
	return out
}
