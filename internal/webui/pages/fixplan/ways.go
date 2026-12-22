// SPDX-License-Identifier: MIT

package fixplan

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func escape(id string) string { return url.QueryEscape(id) }

// accounts is the address of something to do with one account on the page Accounts.
func accounts(verb, id string) string { return "/accounts?" + verb + "=" + escape(id) }

func link(name, address string) widgets.Action {
	return widgets.Action{ID: name, Label: kit.Msg("web.fixplan.do." + name), Href: address}
}

// ways are the buttons that take a step further, the best one first. Members who may only look get
// the pages where there is something to see.
func (p *plan) ways(ctx context.Context, step fixplan.Step, canEdit bool) []widgets.Action {
	var out []widgets.Action
	switch step.State {
	case fixplan.Unknown:
		if canEdit {
			out = supply(step.Lack)
		}
	case fixplan.FindOut:
		if canEdit {
			out = []widgets.Action{lookUp(ctx, step.Kind)}
		}
	case fixplan.ToDo, fixplan.NoEnd:
		out = p.act(ctx, step, canEdit)
	}
	for i := range out {
		out[i].Variant = kit.Outline
		if i == 0 {
			out[i].Variant = kit.Primary
		}
	}
	return out
}

func (p *plan) act(ctx context.Context, step fixplan.Step, canEdit bool) []widgets.Action {
	switch step.Kind {
	case fixplan.ExpensiveDebt, fixplan.AllDebts, fixplan.CheapDebt, fixplan.Home:
		return []widgets.Action{link("payoff", "/debt")}
	case fixplan.Give:
		return []widgets.Action{link("goals", "/goals")}
	}
	invest := link("invest", "/investments")
	switch {
	case !canEdit && step.Kind == fixplan.RothAndHealth:
		return []widgets.Action{invest}
	case !canEdit:
		return nil
	}
	done := widgets.Action{ID: "done", Label: kit.Msg("web.fixplan.do.done"), OnClick: func() { p.say(step.Kind, fixplan.Yes, p.close) }}
	switch step.Kind {
	case fixplan.Starter, fixplan.Reserve:
		return []widgets.Action{save(ctx, step), link("move", "/accounts?open=transfer")}
	case fixplan.Deductibles, fixplan.Ahead, fixplan.College:
		return []widgets.Action{save(ctx, step), done}
	case fixplan.RothAndHealth:
		return []widgets.Action{done, invest}
	}
	return []widgets.Action{done, lookUp(ctx, step.Kind)}
}

// save leads to a goal: the one there is for emergencies, else a new one that is filled in already.
func save(ctx context.Context, step fixplan.Step) widgets.Action {
	s := newest(step.Savings)
	if s.GoalID != "" && step.Kind != fixplan.Deductibles {
		return link("aside", "/goals?aside="+escape(s.GoalID))
	}
	goal := url.Values{design.OpenKey: {design.OpenNew}, "title": {i18n.T(ctx, "web.fixplan.goal."+string(step.Kind))}}
	if s.Short != nil {
		goal.Set("amount", money.FormatMinor(s.Short.Amount, currency.Decimals(s.Short.Currency)))
	}
	return link("goal", "/goals?"+goal.Encode())
}

// lookUp makes a to-do of what a step needs somebody to find out or arrange.
func lookUp(ctx context.Context, kind fixplan.StepKind) widgets.Action {
	todo := url.Values{design.OpenKey: {design.OpenNew}, "title": {i18n.T(ctx, "web.fixplan.todo."+string(kind))}}
	return link("todo", "/todo?"+todo.Encode())
}

// supply leads to where the missing thing is added. A month has to pass by itself.
func supply(lack *fixplan.Lack) []widgets.Action {
	switch newest(lack).Kind {
	case fixplan.InterestRate:
		return []widgets.Action{link("rate", accounts("edit", lack.AccountID))}
	case fixplan.ExchangeRate:
		return []widgets.Action{link("exchange", "/settings?view=currencies")}
	case fixplan.Balance:
		return []widgets.Action{link("account", accounts("open", lack.AccountID))}
	case fixplan.Spending:
		return []widgets.Action{link("spending", "/transactions?open="+design.OpenNew)}
	}
	return nil
}
