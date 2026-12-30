// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// opening says whether the money reaches, surfaces late bills first with immediate payment actions,
// and leads to what is behind the answer.
func (p *page) opening(ctx context.Context, s sheet, rev recurring.Review) *design.Opening {
	if s.Today.IsZero() || s.Empty {
		return nil
	}
	out := &design.Opening{Answer: answer(ctx, s)}
	link := func(id string, label kit.Text, at panel) {
		out.Links = append(out.Links, widgets.Action{ID: id, Label: label, Href: at.href()})
	}
	if s.Opening.Case != recurring.CaseNoCash {
		link("sum", kit.Msg("web.recurring.link.sum"), panel{openVerb, sumID})
	}
	if n := rev.Count + len(s.Absent); n > 0 {
		link("check", kit.Lit(design.Plural(ctx, "web.recurring.link.check", n)), panel{openVerb, checkID})
	}
	switch s.Opening.Case {
	case recurring.CaseTight, recurring.CaseUnderKeep, recurring.CaseRunsOut:
		link("help", kit.Msg("web.recurring.link.help"), panel{openVerb, helpID})
	}
	if s.CanEdit && s.Forecast.NextIncome.IsZero() {
		out.Links = append(out.Links, widgets.Action{ID: "pay", Label: kit.Msg("web.recurring.link.pay"),
			Href: "?" + url.Values{openVerb: {design.OpenNew}, wayKey: {comesIn}}.Encode()})
	}
	if !s.Opening.StopsOn.IsZero() && s.Opening.Case != recurring.CaseNoCash && !provenShort(s.Opening) {
		out.Links = append(out.Links, widgets.Action{ID: "rates", Label: kit.Msg("web.recurring.answer.addRate"),
			Href: "/settings?view=currencies"})
	}
	for _, need := range s.Needs {
		if need.Kind == recurring.AccountOverdrawn || need.Kind == recurring.AccountShort {
			out.Attention = append(out.Attention, attention(ctx, s, need))
		}
	}
	for _, due := range s.Overdue[:min(len(s.Overdue), firstLate)] {
		out.Attention = append(out.Attention, p.lateAttention(ctx, s, due))
	}
	if line, some := absentAttention(ctx, s); some {
		out.Attention = append(out.Attention, line)
	}
	for _, need := range s.Needs {
		if need.Kind != recurring.AccountOverdrawn && need.Kind != recurring.AccountShort {
			out.Attention = append(out.Attention, attention(ctx, s, need))
		}
	}
	for _, offer := range rev.CardOffers {
		out.Attention = append(out.Attention, cardOfferAttention(offer))
	}
	return out
}

// absentAttention is one quiet line about income that has not come in, however many payments that are. The drawer
// that it leads to asks about each.
func absentAttention(ctx context.Context, s sheet) (design.Attention, bool) {
	out := design.Attention{ID: "absent", Tone: design.Watch,
		Action: widgets.Action{ID: "do-absent", Label: kit.Msg("web.recurring.act.review"), Href: panel{openVerb, checkID}.href()}}
	sum := s.AbsentTotal
	switch count := len(s.Absent); {
	case count == 0:
		return out, false
	case count == 1:
		due := s.Absent[0]
		out.Text = design.Say("web.recurring.need.absent", design.Word("name", due.Name), design.Word("amount", size(due.Amount)),
			design.Word("day", design.Day(ctx, due.Day, s.Today)))
	case len(sum.Missing) > 0:
		out.Text = design.SayCount("web.recurring.need.absentCount", count)
	default:
		out.Text = design.SayCount("web.recurring.need.absentSum", count, design.Word("amount", design.AmountText(sum.Amount)))
	}
	return out, true
}

func cardOfferAttention(offer recurring.CardOffer) design.Attention {
	id := "card-offer-" + offer.ItemID
	return design.Attention{
		ID: id, Tone: design.Watch,
		Text:   design.Say("web.recurring.need.cardOffer", design.Word("name", offer.Name), design.Word("card", offer.Card)),
		Action: widgets.Action{ID: "do-" + id, Label: kit.Msg("web.recurring.act.review"), Href: panel{openVerb, checkID}.href()},
	}
}

func (p *page) lateAttention(ctx context.Context, s sheet, due recurring.Due) design.Attention {
	out := design.Attention{
		ID:   "late-" + keyOf(due),
		Tone: design.Bad,
		Text: design.LateSentence(ctx, design.LatePayment{BillID: due.BillID, Name: due.Name, ToDebt: due.ItemID == "", Day: due.Day, Amount: due.Amount.Abs()}, s.Today),
	}
	if s.CanEdit && due.Way != "" {
		action := p.payAction(ctx, due)
		action.ID = "late-" + action.ID
		out.Action = action
	}
	return out
}

func attention(ctx context.Context, s sheet, need recurring.Need) design.Attention {
	name, amount := design.Word("name", need.Name), design.Word("amount", design.AmountText(need.Amount.Amount))
	id := string(need.Kind) + "-" + need.ID + need.Name
	switch need.Kind {
	case recurring.ChargingAgain:
		return design.Attention{
			ID: id, Tone: design.Watch, Text: chargingSentence(ctx, need.Name, need.Amount, need.Day, s.Today),
			Action: widgets.Action{ID: "do-" + id, Label: kit.Msg("web.recurring.act.review"), Href: panel{openVerb, checkID}.href()},
		}
	case recurring.AccountOverdrawn:
		out := design.Attention{ID: id, Tone: design.Bad, Text: design.Say("web.recurring.need.overdrawn", name, amount)}
		if s.CanEdit {
			out.Action = accountShortAction(s.CanTransfer, id, need.ID, need.Amount.Amount)
		}
		return out
	}
	out := design.Attention{ID: id, Tone: design.Bad, Text: after("web.recurring.need.short", need.Cause, name, amount, design.Word("day", design.OnDay(ctx, need.Day, s.Today)))}
	if s.CanEdit {
		out.Action = accountShortAction(s.CanTransfer, id, need.ID, need.Amount.Amount)
	}
	return out
}

func accountShortAction(canTransfer bool, id, accountID string, amount money.Money) widgets.Action {
	if canTransfer {
		return widgets.Action{ID: "do-" + id, Label: kit.Msg("web.recurring.act.move"), Href: design.MoveTo(accountID, amount)}
	}
	return widgets.Action{ID: "do-" + id, Label: kit.Msg("web.recurring.do.transactions"),
		Href: "/transactions?" + url.Values{"account": {accountID}}.Encode()}
}

// answer is about the whole household, cash and savings together. What is late comes first.
func answer(ctx context.Context, s sheet) []design.Sentence {
	o := s.Opening
	until := design.Word("day", design.Day(ctx, o.Until, s.Today))
	amount := func(text string, tone design.Tone) design.Part { return design.Figure("amount", text, tone) }
	on := func(day time.Time) design.Part { return design.Word("on", design.OnDay(ctx, day, s.Today)) }
	var out []design.Sentence
	if o.Late > 0 {
		out = append(out, late(s))
	}
	switch {
	case o.Case == recurring.CaseNoCash:
		if len(o.Missing) > 0 {
			return append(out, design.Say("web.recurring.answer.noRate", design.Word("currencies", design.Listed(ctx, o.Missing))))
		}
		out = append(out, design.Say("web.recurring.answer.noCash"))
	case o.Case == recurring.CaseNothingDue:
		out = append(out, design.Say("web.recurring.answer.none", until))
	case provenShort(o):
		out = append(out, after("web.recurring.answer.short", o.ShortAfter, amount(design.AmountText(o.Short.Amount), design.Bad), on(o.Short.Day)))
		if o.Low.Day.After(o.Short.Day) && (o.StopsOn.IsZero() || o.Low.Day.Before(o.StopsOn)) {
			out = append(out, design.Say("web.recurring.answer.worse", amount(size(o.Low.Amount), design.Bad), on(o.Low.Day)))
		}
	case !o.StopsOn.IsZero():
		out = append(out, stopsSentence(ctx, o, s.Today))
	case o.ShortAccount != "":
		out = append(out, design.Say("web.recurring.answer.accountShort",
			design.Word("account", o.ShortAccount),
			amount(design.AmountText(o.ShortAccountAmount), design.Bad),
			on(o.ShortAccountDay),
			design.Word("low", design.AmountText(o.Low.Amount))))
	case o.Case == recurring.CaseUnderKeep:
		out = append(out, design.Say("web.recurring.answer.tight", until, amount(design.AmountText(o.Low.Amount), design.Watch), on(o.Low.Day)),
			design.Say("web.recurring.answer.keep", design.Word("keep", design.AmountText(o.Keep))))
	case o.Case == recurring.CaseTight:
		out = append(out, design.Say("web.recurring.answer.tight", until, amount(design.AmountText(o.Low.Amount), design.Watch), on(o.Low.Day)))
	default:
		if o.Late > 0 {
			out = append(out, design.SayCount("web.recurring.answer.lateEnough", o.Late, until))
			break
		}
		out = append(out, design.Say("web.recurring.answer.enough", until, amount(design.AmountText(o.Low.Amount), design.Plain)))
	}
	if len(o.Missing) > 0 {
		out = append(out, design.Say("web.recurring.answer.missing", design.Word("currencies", design.Listed(ctx, o.Missing))))
	}
	return out
}

func provenShort(o recurring.Opening) bool {
	return o.Case == recurring.CaseRunsOut && (o.StopsOn.IsZero() || o.Short.Day.Before(o.StopsOn))
}

func stopsSentence(ctx context.Context, o recurring.Opening, today time.Time) design.Sentence {
	return design.Say("web.recurring.answer.untilUnknown",
		design.Word("day", design.Day(ctx, o.StopsOn, today)),
		design.Word("bill", o.StopsBill),
		design.Word("currency", o.StopsCurrency))
}

// late says how many bills are late and what they come to. While a filter hides some of them the sum
// is not that of all, and neither is one without an exchange rate or with what a card paid.
func late(s sheet) design.Sentence {
	for _, stretch := range s.Ahead {
		if stretch.Kind == recurring.StretchLate && stretch.Count == s.Opening.Late && len(stretch.ToPay.Missing) == 0 {
			return design.SayCount("web.recurring.answer.lateSum", s.Opening.Late, design.Figure("amount", design.AmountText(stretch.ToPay.Amount), design.Bad))
		}
	}
	return design.SayCount("web.recurring.answer.late", s.Opening.Late)
}

// after is a sentence that names the bill after which something happens, when it is known.
func after(key, bill string, parts ...design.Part) design.Sentence {
	if bill == "" {
		return design.Say(key, parts...)
	}
	return design.Say(key+".after", append(parts, design.Word("bill", bill))...)
}

// missingList names the currencies of several lists, each once.
func missingList(ctx context.Context, lists ...[]string) string {
	return design.Listed(ctx, design.Together(lists...))
}

// chargingSentence describes charges on a cancelled subscription without showing $0 when a currency has no rate.
func chargingSentence(ctx context.Context, name string, total kernel.Total, day, today time.Time) design.Sentence {
	when := design.Word("day", design.OnDay(ctx, day, today))
	if len(total.Missing) > 0 {
		currencies := design.Word("currencies", design.Listed(ctx, design.Together(total.Missing)))
		if total.Amount.IsZero() {
			return design.Say("web.recurring.need.charging.missing", design.Word("name", name), when, currencies)
		}
		return design.Say("web.recurring.need.charging.without", design.Word("name", name), design.Word("amount", design.AmountText(total.Amount)), when, currencies)
	}
	return design.Say("web.recurring.need.charging", design.Word("name", name), design.Word("amount", design.AmountText(total.Amount)), when)
}
