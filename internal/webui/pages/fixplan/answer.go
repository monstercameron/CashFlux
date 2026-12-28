// SPDX-License-Identifier: MIT

package fixplan

import (
	"context"
	"slices"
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
	if len(p.Overdrawn)+len(p.Late) > 0 {
		out.Answer = afterThat(ctx, p)
		out.Attention, out.More = urgent(ctx, p)
	}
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

// mostUrgent is how many lines Opening shows.
const mostUrgent = 3

// urgent names what cannot wait for a step: every overdrawn account and every late bill, with its amount and the way
// to settle it. When these are too many lines, the late bills share one, because Bills lists them.
func urgent(ctx context.Context, p fixplan.Page) (lines []design.Attention, more *widgets.Action) {
	var late []design.Attention
	if len(p.Late) > 1 && len(p.Late)+len(p.Overdrawn) > mostUrgent {
		late = append(late, lateTogether(ctx, p))
	} else {
		for _, l := range p.Late {
			late = append(late, design.LateAttention(ctx, design.LatePayment{BillID: l.BillID, ToDebt: l.ToDebt, Name: l.Name, Day: l.Day, Amount: l.Amount}, p.Today, p.CanEdit, ""))
		}
	}
	shown := min(len(p.Overdrawn), mostUrgent-len(late))
	for _, o := range p.Overdrawn[:shown] {
		lines = append(lines, design.OverdrawnAttention(ctx, o.AccountID, o.Name, o.By, p.CanEdit))
	}
	if rest := len(p.Overdrawn) - shown; rest > 0 {
		more = &widgets.Action{ID: "overdrawn", Href: "/accounts", Label: kit.Lit(i18n.Plural(ctx, "web.fixplan.urgent.overdrawn", float64(rest), design.Count("count", rest)))}
	}
	return append(lines, late...), more
}

// lateTogether is all late bills in one line. Their sum is left out when an exchange rate is missing in it.
func lateTogether(ctx context.Context, p fixplan.Page) design.Attention {
	names := make([]string, len(p.Late))
	for i, l := range p.Late {
		names[i] = l.Name
	}
	key := "web.fixplan.urgent.late"
	if !p.LateTotal.Complete() {
		key = "web.fixplan.urgent.lateCount"
	}
	return design.Attention{ID: "late", Tone: design.Bad,
		Text: design.SayCount(key, len(p.Late), design.Word("amount", design.AmountText(p.LateTotal.Amount)),
			design.Word("names", strings.Join(names, i18n.T(ctx, "web.fixplan.sep")))),
		Action: widgets.Action{ID: "do-late", Label: kit.Msg("web.fixplan.urgent.bills"), Href: "/recurring"}}
}

// afterThat says that the steps wait, and which one is next.
func afterThat(ctx context.Context, p fixplan.Page) []design.Sentence {
	first := design.Say("web.fixplan.answer.urgent")
	if p.Now >= len(p.Steps) {
		return []design.Sentence{first}
	}
	step := p.Steps[p.Now]
	return []design.Sentence{first, design.Say("web.fixplan.answer.urgent.then", design.Word("number", design.CountText(step.Number)), design.Word("step", stepTitle(ctx, step)))}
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
		Label: kit.Lit(i18n.Plural(ctx, "web.fixplan.rateless", float64(count), i18n.Str("account", debt.Name), design.Count("count", count)))}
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
		return []design.Sentence{design.Say("web.fixplan.answer.all", design.Word("steps", design.CountText(len(p.Steps))))}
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
