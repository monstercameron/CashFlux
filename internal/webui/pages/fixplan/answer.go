// SPDX-License-Identifier: MIT

package fixplan

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func opening(ctx context.Context, p fixplan.Page) *design.Opening {
	if len(p.Steps) == 0 {
		return nil
	}
	out := &design.Opening{Answer: whatNow(ctx, p)}
	if old := p.Old; old != nil && p.CanEdit {
		label := kit.Msg("web.fixplan.old.never", i18n.Str("account", old.Name))
		if !old.Checked.IsZero() {
			label = kit.Msg("web.fixplan.old", i18n.Str("account", old.Name), i18n.Str("day", design.Day(ctx, old.Checked, p.Today)))
		}
		out.Links = append(out.Links, widgets.Action{ID: "old", Label: label, Href: accounts("confirm", old.AccountID)})
	}
	if action, ok := rateless(ctx, p); ok {
		out.Links = append(out.Links, action)
	}
	return out
}

// rateless leads to the debts without an interest rate, because the plan cannot place them. When
// the step to do now is about them, they are in its list.
func rateless(ctx context.Context, p fixplan.Page) (widgets.Action, bool) {
	i := slices.IndexFunc(p.Steps, func(s fixplan.Step) bool { return unrated(s) > 0 })
	if i < 0 || i == p.Now {
		return widgets.Action{}, false
	}
	count := unrated(p.Steps[i])
	debt := p.Steps[i].Debts[slices.IndexFunc(p.Steps[i].Debts, noRate)]
	action := widgets.Action{ID: "rateless", Href: "/debt?open=" + escape(debt.AccountID),
		Label: kit.Lit(i18n.Plural(ctx, "web.fixplan.rateless", float64(count), i18n.Str("account", debt.Name), i18n.Int("count", count)))}
	switch {
	case count > 1:
		action.Href = "/debt"
	case p.CanEdit:
		action.Href = accounts("edit", debt.AccountID)
	}
	return action, true
}

// whatNow is the answer of the page: what to do about the first step that is not done.
func whatNow(ctx context.Context, p fixplan.Page) []design.Sentence {
	if p.Now >= len(p.Steps) {
		return []design.Sentence{design.Say("web.fixplan.answer.all", design.Word("steps", strconv.Itoa(len(p.Steps))))}
	}
	step := p.Steps[p.Now]
	switch step.State {
	case fixplan.NoEnd:
		return []design.Sentence{design.Say("web.fixplan.answer.noEnd")}
	case fixplan.Unknown:
		return missing(ctx, "web.fixplan.answer.lack.", step, p)
	case fixplan.FindOut:
		return []design.Sentence{design.Say("web.fixplan.answer.find." + string(step.Kind))}
	case fixplan.Ask:
		switch {
		case !p.CanEdit:
			return []design.Sentence{design.SayCount("web.fixplan.answer.askOthers", p.Questions)}
		case p.Done == 0:
			return []design.Sentence{design.SayCount("web.fixplan.answer.ask", p.Questions)}
		}
		return []design.Sentence{design.SayCount("web.fixplan.answer.askNext", p.Questions)}
	}
	return []design.Sentence{toDo(step)}
}

// toDo names the thing to do, with its amount where the records have one.
func toDo(step fixplan.Step) design.Sentence {
	switch step.Kind {
	case fixplan.ExpensiveDebt, fixplan.AllDebts:
		return payOff("web.fixplan.answer.debt", step.Debts)
	case fixplan.CheapDebt, fixplan.Home:
		return payOff("web.fixplan.answer.cheap", step.Debts)
	case fixplan.Starter, fixplan.Reserve:
		if s := step.Savings; s != nil && s.Short != nil && s.Target != nil {
			return design.Say("web.fixplan.answer."+string(step.Kind), figure("amount", *s.Short), design.Word("target", design.AmountText(*s.Target)))
		}
	}
	return design.Say("web.fixplan.answer." + string(step.Kind))
}

// payOff names the first of the debts. Names stay out of the figures, which never wrap.
func payOff(key string, debts []fixplan.Debt) design.Sentence {
	if len(debts) == 0 {
		return design.Say("web.fixplan.debts.none")
	}
	first := debts[0]
	account := design.Word("account", first.Name)
	switch {
	case first.Overdrawn:
		return design.Say("web.fixplan.answer.overdrawn", account, design.Figure("amount", design.AmountText(first.Owed), design.Bad))
	case first.Rate == nil:
		return design.Say(key+".noRate", account, figure("amount", first.Owed))
	}
	return design.Say(key, account, figure("amount", first.Owed), design.Word("rate", design.RateText(*first.Rate)))
}

// missing says what has to be added before a step can be judged. Prefix sets the sentences of the
// page apart from those about one step.
func missing(ctx context.Context, prefix string, step fixplan.Step, p fixplan.Page) []design.Sentence {
	lack := step.Lack
	if lack == nil {
		return nil
	}
	parts := []design.Part{design.Word("account", lack.Name), design.Word("currencies", strings.Join(lack.Currencies, i18n.T(ctx, "web.fixplan.sep")))}
	if !lack.From.IsZero() {
		parts = append(parts, design.Figure("day", design.Day(ctx, lack.From, p.Today), design.Plain))
	}
	return []design.Sentence{design.Say(prefix+string(lack.Kind), parts...)}
}

func figure(name string, amount money.Money) design.Part {
	return design.Figure(name, design.AmountText(amount), design.Plain)
}
