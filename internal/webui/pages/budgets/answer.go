// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// answer says what is left and what went over. Without budgets the empty view speaks for it.
func (p *plan) answer(ctx context.Context, page budgets.Page) *design.Opening {
	if page.Opening.Case == "" {
		return nil
	}
	if page.Opening.Case == budgets.NoBudgets {
		if page.Method != budgets.ZeroBased {
			return nil
		}
		note := unplanned(page)
		if len(note) == 0 {
			return nil
		}
		out := &design.Opening{Subject: answerSubject(page), Answer: slices.Concat(note, partial(ctx, page))}
		if page.CanEdit {
			out.Links = append(out.Links, p.nextSteps(page)...)
		}
		return out
	}
	out := &design.Opening{Subject: answerSubject(page), Answer: slices.Concat(standing(ctx, page), partial(ctx, page), unplanned(page))}
	if page.Method == budgets.ZeroBased {
		out.Answer = slices.Concat(unplanned(page), standing(ctx, page), partial(ctx, page))
	}
	if page.Short != nil {
		out.Links = append(out.Links, seeShort(page))
	}
	if page.CanEdit {
		out.Links = append(out.Links, p.nextSteps(page)...)
	}
	for _, concern := range page.Concerns {
		if need, known := p.need(ctx, concern, page); known {
			out.Attention = append(out.Attention, need)
		}
	}
	return out
}

// answerSubject names what the month answer is about without the month number, so turning months
// keeps the held height while switching method, member, or view drops it.
func answerSubject(page budgets.Page) string {
	return "month:" + string(page.Method) + ":" + page.MemberID
}

// seeShort leads to what the accounts are needed for: to Bills, or to Home, which adds up all of it.
func seeShort(page budgets.Page) widgets.Action {
	see := widgets.Action{ID: "short", Label: kit.Msg("web.budgets.answer.short.see"), Href: "/recurring"}
	switch {
	case !page.Short.Unpaid():
		see.Label, see.Href = kit.Msg("web.budgets.answer.short.see.home"), "/"
	case page.MemberID != "": // Bills shows those of everybody.
		see.Label = kit.Msg("web.budgets.answer.short.see.household")
	}
	return see
}

// nextSteps are the ways on from the answer: to give the rest of the income a job, or to say what the method
// needs to know first.
func (p *plan) nextSteps(page budgets.Page) []widgets.Action {
	allocate := widgets.Action{ID: "allocate", Label: kit.Msg("web.budgets.plan.allocate"), Href: "/allocate"}
	if page.Phase == budgets.Future {
		allocate.Href = p.elsewhere("month", page.From.Format("2006-01"), openVerb, planID)
	}
	switch {
	case page.Opening.Case == budgets.FlexUnset:
		return []widgets.Action{{ID: "change", Label: kit.Msg("web.budgets.flex.set"), Href: panel{verb: openVerb, id: everydayID}.href()}}
	case page.EarnsNothing():
		return []widgets.Action{{ID: "income", Label: kit.Msg("web.budgets.plan.setIncome"), Href: panel{verb: openVerb, id: rulesID}.href()}}
	case !page.Spare():
		return nil
	case page.Short != nil && page.Method != budgets.ZeroBased: // There is nothing to give out while the accounts need it all.
		return nil
	case page.Method == budgets.ZeroBased:
		plan := widgets.Action{ID: "plan", Label: kit.Msg("web.budgets.next.title", i18n.Str("month", design.Month(page.From))), Href: p.elsewhere("month", page.From.Format("2006-01"), openVerb, planID)}
		if page.Phase == budgets.Future || page.Short != nil {
			return []widgets.Action{plan}
		}
		return []widgets.Action{plan, allocate}
	}
	return []widgets.Action{allocate}
}

func say(key string, parts ...design.Part) design.Sentence {
	return design.Say("web.budgets.answer."+key, parts...)
}

// sum is a total inside a sentence.
func sum(name string, total kernel.Total, tone design.Tone) design.Part {
	return design.Figure(name, design.AmountText(total.Amount), tone)
}

// lasting is what is left of all budgets together, and whether it lasts to the end. What went over
// stands below it, with what to do about it.
func lasting(ctx context.Context, page budgets.Page) []design.Sentence {
	whole, day := page.Whole, design.Word("day", design.Day(ctx, page.To, page.Today))
	after := whole.LeftAfterTransfer()
	left := design.Figure("amount", design.AmountText(after), design.Plain)
	paid := design.Word("paid", design.AmountText(whole.PaidByTransfer))
	switch over := whole.Over(); {
	case !over.IsZero():
		return []design.Sentence{say("whole.over", design.Figure("amount", design.AmountText(over), design.Bad), design.Word("month", design.Month(page.From)))}
	case after.IsZero():
		return []design.Sentence{say("spent", day)}
	case whole.DaysLeft == 0:
		out := []design.Sentence{say("whole.last", left)}
		bills := design.Word("bills", design.AmountText(whole.Bills.Amount))
		switch {
		case whole.PaidByTransfer.IsPositive() && whole.Bills.Amount.IsPositive():
			out = append(out, say("whole.paidAndBills", paid, bills))
		case whole.PaidByTransfer.IsPositive():
			out = append(out, say("whole.paid", paid))
		case whole.Bills.Amount.IsPositive():
			out = append(out, say("whole.bills", bills))
		}
		return out
	}
	holds := "whole.left"
	if page.Method == budgets.Envelope {
		holds = "whole.envelopes"
	}
	out := []design.Sentence{say(holds, left, day)}
	bills, each := design.Word("bills", design.AmountText(whole.Bills.Amount)), design.Word("each", design.AmountText(whole.PerDay))
	switch {
	case whole.PaidByTransfer.IsPositive() && whole.Bills.Amount.IsPositive() && whole.PerDay.IsPositive():
		out = append(out, say("whole.paidAndBillsAndDay", paid, bills, each))
	case whole.PaidByTransfer.IsPositive() && whole.PerDay.IsPositive():
		out = append(out, say("whole.paidAndDay", paid, each))
	case whole.PaidByTransfer.IsPositive() && whole.Bills.Amount.IsPositive():
		out = append(out, say("whole.paidAndBills", paid, bills))
	case whole.PaidByTransfer.IsPositive():
		out = append(out, say("whole.paid", paid))
	case whole.PerDay.IsPositive() && whole.Bills.Amount.IsPositive():
		out = append(out, say("whole.billsAndDay", bills, each))
	case whole.PerDay.IsPositive():
		out = append(out, say("whole.day", each))
	case whole.Bills.Amount.IsPositive():
		out = append(out, say("whole.bills", bills))
	}
	switch {
	case whole.TooEarly:
	case !whole.Lasts && !whole.RunsOut.IsZero():
		out = append(out, say("whole.runsOut", design.Figure("day", design.Day(ctx, whole.RunsOut, page.Today), design.Watch)))
	case !whole.Lasts:
		out = append(out, say("whole.aside", design.Word("amount", roughly(whole.EndsWith.Abs()))))
	case whole.EndsWith.IsPositive():
		out = append(out, say("whole.lasts", design.Word("amount", roughly(whole.EndsWith))))
	default:
		out = append(out, say("whole.just"))
	}
	return out
}

// standing says how the plan is doing. While nothing in the accounts is free, it says so in the same breath and leaves
// out how much that is a day and whether it lasts, because nobody can spend it. A plan without anything left promises
// nothing, so that it only names what cannot be paid.
func standing(ctx context.Context, page budgets.Page) []design.Sentence {
	if page.Short == nil {
		return planned(ctx, page)
	}
	if left := page.PlanLeft(); left != nil {
		return []design.Sentence{short(ctx, page, "plan.", design.Word("left", design.AmountText(*left)))}
	}
	if !page.Short.Unpaid() {
		return planned(ctx, page)
	}
	return append(planned(ctx, page), short(ctx, page, ""))
}

// short words what the accounts lack, for everyone or for the member in view.
func short(ctx context.Context, page budgets.Page, about string, parts ...design.Part) design.Sentence {
	lack, tone := page.Short, design.Bad
	if !lack.Unpaid() {
		tone = design.Watch
	}
	key := about + string(lack.For)
	if page.MemberID != "" {
		key += ".member"
	}
	return say(key, append(parts, sum("amount", lack.By, tone), design.Word("day", design.Day(ctx, lack.Until, page.Today)), design.Word("member", page.Member))...)
}

// planned is what the budgets alone say.
func planned(ctx context.Context, page budgets.Page) []design.Sentence {
	if page.Whole != nil {
		return lasting(ctx, page)
	}
	o := page.Opening
	day := design.Word("day", design.Day(ctx, page.To, page.Today))
	month := design.Word("month", design.Month(page.From))
	plain, bad := sum("amount", o.Amount, design.Plain), sum("amount", o.Amount, design.Bad)
	rest := func(first design.Sentence) []design.Sentence {
		if o.Left.Amount.IsPositive() {
			return []design.Sentence{first, say("rest", design.Word("left", design.AmountText(o.Left.Amount)), day)}
		}
		return []design.Sentence{first}
	}
	switch o.Case {
	case budgets.AllFine:
		return []design.Sentence{say("fine", sum("amount", o.Left, design.Plain), day)}
	case budgets.OneOver:
		return rest(say("over", design.Word("budget", o.Budget), bad))
	case budgets.ManyOver:
		return rest(design.SayCount("web.budgets.answer.overMany", o.Count, bad))
	case budgets.NothingLeft:
		return []design.Sentence{say("spent", day)}
	case budgets.OnlySaving:
		return []design.Sentence{say("saving", plain, design.Word("of", design.AmountText(o.Of.Amount)))}
	case budgets.PastFine:
		return []design.Sentence{say("past.fine", plain, month)}
	case budgets.PastOver:
		return []design.Sentence{say("past.over", bad, month)}
	case budgets.NextFits:
		return []design.Sentence{say("next.fits", plain, month, design.Word("of", design.AmountText(o.Of.Amount)))}
	case budgets.NextOver:
		return []design.Sentence{say("next.over", bad, month)}
	case budgets.NextPlain:
		return []design.Sentence{say("next.plain", plain, month)}
	case budgets.FlexLeft:
		return []design.Sentence{say("flex.left", plain, day)}
	case budgets.FlexOver:
		return []design.Sentence{say("flex.over", bad)}
	case budgets.FlexUnset:
		if page.Pool != nil && page.Pool.NoRate != "" {
			return []design.Sentence{say("flex.noRate", design.Word("currency", page.Pool.NoRate))}
		}
		return []design.Sentence{say("flex.none")}
	case budgets.NoRates:
		return []design.Sentence{say("unknown", design.Word("currencies", design.Listed(ctx, o.Left.Missing)))}
	}
	return nil
}

// partial names the currencies the amounts leave out.
func partial(ctx context.Context, page budgets.Page) []design.Sentence {
	o := page.Opening
	missing := slices.Concat(o.Amount.Missing, o.Left.Missing, o.Of.Missing)
	if whole := page.Whole; whole != nil {
		missing = append(missing, slices.Concat(whole.Left.Missing, whole.Bills.Missing)...)
	}
	if page.Short != nil {
		missing = append(missing, page.Short.By.Missing...)
	}
	if len(missing) == 0 || o.Case == budgets.NoRates {
		return nil
	}
	slices.Sort(missing)
	return []design.Sentence{say("partial", design.Word("currencies", design.Listed(ctx, slices.Compact(missing))))}
}

// unplanned is about the income without a job. That more was given out than comes in is said below,
// with what to do about it.
func unplanned(page budgets.Page) []design.Sentence {
	var out []design.Sentence
	if n := len(page.IncomeCategoriesGone); n > 0 {
		out = append(out, design.SayCount("web.budgets.answer.incomeGone", n))
	}
	switch free := page.Unassigned; {
	case page.EarnsNothing():
		out = append(out, say("noIncome"))
	case page.Spare() && page.Method == budgets.ZeroBased:
		out = append(out, say("toPlan.month", design.Figure("amount", design.AmountText(*free), design.Plain), design.Word("month", design.Month(page.From))))
	case page.Spare():
		out = append(out, say("toPlan", design.Word("amount", design.AmountText(*free))))
	case page.Method == budgets.ZeroBased && page.Phase != budgets.Past && free != nil && free.IsZero():
		out = append(out, allPlanned(page))
	}
	return out
}

// allPlanned says that all the income has a job, and what budgets may spend on top of it in this month only.
func allPlanned(page budgets.Page) design.Sentence {
	if page.Once.Amount.IsPositive() {
		return say("allPlanned.once", design.Word("amount", design.AmountText(page.Once.Amount)), design.Word("month", design.Month(page.From)))
	}
	return say("allPlanned")
}

// need words a concern and offers what settles it. It leaves out what this person can do nothing
// about.
func (p *plan) need(ctx context.Context, c budgets.Concern, page budgets.Page) (design.Attention, bool) {
	out := design.Attention{ID: "need-" + string(c.Kind) + "-" + c.BudgetID, Tone: design.Watch}
	parts := []design.Part{
		design.Word("budget", c.Budget), design.Figure("amount", design.AmountText(c.Amount), design.Plain),
		design.Word("day", design.Day(ctx, c.Day, page.Today)), design.Word("month", design.Month(c.Day)), design.Word("currencies", design.Listed(ctx, c.Missing)),
	}
	act := func(key string, href string, aria kit.Text) {
		id := "act-" + string(c.Kind)
		if c.BudgetID != "" {
			id += "-" + c.BudgetID
		}
		out.Action = widgets.Action{ID: id, Label: kit.Msg("web.budgets." + key), Href: href}
		out.ActionLabel = aria
	}
	budgetArg := design.Named("budget", c.Budget)
	see := func() {
		act("alert.see", panel{verb: openVerb, id: c.BudgetID}.href(), kit.Msg("web.budgets.alert.seeFor", budgetArg))
	}
	move := func(id string, aria kit.Text) {
		if act("row.move", panel{verb: coverVerb, id: id}.href(), aria); !page.CanEdit {
			see()
		}
	}
	text := func(key string, count int) {
		if out.Text = design.Say("web.budgets.alert."+key, parts...); count > 0 {
			out.Text = design.SayCount("web.budgets.alert."+key, count, parts...)
		}
	}
	switch c.Kind {
	case budgets.IsOver, budgets.EndsOver, budgets.EndedOver:
		out.Tone = design.Bad
		move(c.BudgetID, kit.Msg("web.budgets.alert.moveFor", budgetArg))
		text(overAlertKey(c), overAlertCount(c))
	case budgets.SeveralOver:
		out.Tone = design.Bad
		if move(everyID, kit.Msg("web.budgets.alert.moveAll")); !page.CanEdit {
			act("alert.see", panel{verb: openVerb, id: page.Budgets[0].ID}.href(), kit.Msg("web.budgets.alert.seeFor", design.Named("budget", page.Budgets[0].Name))) // the worst comes first
		}
		text("many", c.Count)
	case budgets.BillsShort:
		move(c.BudgetID, kit.Msg("web.budgets.alert.moveFor", budgetArg))
		text("bills", 0)
	case budgets.TooFastNow:
		see()
		text("pace", 0)
	case budgets.RateMissing:
		act("alert.rate.add", "/settings?view=currencies", kit.Text{})
		text("rate", c.Count)
		return out, page.CanEdit
	case budgets.PlanTooBig:
		act("alert.replan", panel{verb: openVerb, id: planID}.href(), kit.Text{})
		text("plan", 0)
		return out, page.CanEdit
	case budgets.IncomeLate:
		switch {
		case c.Hundredths != 0:
			act("alert.lower", p.elsewhere("month", page.From.Format("2006-01"), openVerb, adjustID, byKey, strconv.Itoa(c.Hundredths)), kit.Text{})
		case page.Saved.Amount.IsPositive(): // No cut of the budgets is enough while so much is to be saved.
			act("plan.accounts", panel{verb: openVerb, id: savingID}.href(), kit.Text{})
		default:
			act("alert.replan", panel{verb: openVerb, id: planID}.href(), kit.Text{})
		}
		text("income", 0)
		return out, page.CanEdit
	case budgets.LeftoverWaits:
		act("alert.decide", p.elsewhere("month", c.Day.Format("2006-01"), openVerb, closeID), kit.Text{})
		text("leftover", 0)
		return out, page.CanEdit
	case budgets.FundsShort:
		act("alert.goals", "/goals", kit.Text{})
		text("funds", 0)
	default:
		return out, false
	}
	return out, true
}

// overAlertKey returns the alert suffix for an overspent budget concern.
func overAlertKey(c budgets.Concern) string {
	switch c.Kind {
	case budgets.EndsOver:
		return "over.last"
	case budgets.EndedOver:
		return "over.past"
	}
	if c.DaysLeft <= 0 {
		return "over.future"
	}
	return "over"
}

func overAlertCount(c budgets.Concern) int {
	if c.Kind == budgets.IsOver && c.DaysLeft > 0 {
		return c.DaysLeft
	}
	return 0
}

// roughly is an amount without cents, as a forecast deserves, but never a bare zero.
func roughly(m money.Money) string {
	if text := design.Whole(m); text != design.Whole(money.Zero(m.Currency)) {
		return text
	}
	return design.AmountText(m)
}
