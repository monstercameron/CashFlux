// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// opening says what there is and whether that is still true. Without accounts there is no answer: the
// empty view speaks for it. A debt to settle can be one that is archived.
func opening(ctx context.Context, s sheet) *design.Opening {
	if s.Accounts == 0 && len(s.debts) == 0 {
		return nil
	}
	answer, missing := standing(ctx, s)
	if len(missing) > 0 {
		answer = append(answer, design.Say("web.accounts.answer.partial"+s.asksForRates(), design.Word("currencies", design.Listed(ctx, missing))))
	}
	if len(s.Opening.Unknown) > 0 {
		answer = append(answer, design.Say("web.accounts.answer.unknown", design.Word("accounts", design.Listed(ctx, accountNames(ctx, s.Opening.Unknown)))))
	}
	out := &design.Opening{Answer: append(answer, freshness(s.Opening)...)}
	if need := debtNeed(ctx, s.debts, s.CanEdit); need != nil {
		out.Attention = append(out.Attention, *need) // first, because the figures of the page depend on it
	}
	saidOverdrawn := false
	for _, concern := range s.Concerns {
		if !s.CanTransfer && !saidOverdrawn && s.Opening.Case == accounts.OneOverdrawn && concern.Kind == accounts.Overdrawn && concern.Account == s.Opening.Account && concern.Amount == s.Opening.Short {
			saidOverdrawn = true
			continue
		}
		out.Attention = append(out.Attention, attention(ctx, concern, s.can(), panelHref))
	}
	return out
}

// standing is the first sentence, and the currencies its amounts leave out.
func standing(ctx context.Context, s sheet) (answer []design.Sentence, missing []string) {
	o := s.Opening
	member := design.Word("member", s.member())
	say := func(key string, parts ...design.Part) {
		if s.look.member != "" {
			key, parts = key+".member", append(parts, member)
			if o.IncludesShared {
				key += ".shared"
			}
		}
		answer = append(answer, design.Say("web.accounts.answer."+key, parts...))
	}
	figure := func(name string, amount kernel.Total) design.Part {
		return design.Figure(name, design.AmountText(amount.Amount), design.Plain)
	}
	switch o.Case {
	case accounts.NoRates:
		return []design.Sentence{design.Say("web.accounts.answer.noRate"+s.asksForRates(), design.Word("currencies", design.Listed(ctx, rateless(o))))}, nil
	case accounts.OneOverdrawn:
		answer = append(answer, design.Say("web.accounts.standing.overdrawn",
			design.Word("account", accountName(ctx, o.Account)), design.Figure("amount", design.AmountText(o.Short), design.Bad)))
		if o.HasCash() {
			say("elsewhere", design.Word("cash", design.AmountText(o.Cash.Amount)))
		}
		return answer, o.Cash.Missing
	case accounts.CashAndCards:
		say("cards", figure("cash", o.Cash), figure("cards", o.Cards))
		return answer, design.Together(o.Cash.Missing, o.Cards.Missing)
	case accounts.CashOnly:
		say("cash", figure("cash", o.Cash))
		return answer, o.Cash.Missing
	case accounts.OnlyOwned:
		key := "owned"
		if o.HasThings { // a house is worth something, and no account holds it
			key = "worth"
		}
		say(key, figure("amount", o.Owned))
		return answer, o.Owned.Missing
	case accounts.OnlyOwed:
		say("owed", figure("amount", o.Owed))
		return answer, o.Owed.Missing
	}
	return nil, nil
}

// member is the name of the member the page is about, or "".
func (s sheet) member() string {
	for _, member := range s.Members {
		if member.ID == s.look.member {
			return member.Name
		}
	}
	return ""
}

// rateless are the currencies that have no exchange rate.
func rateless(o accounts.Opening) []string { return design.Together(o.Owned.Missing, o.Owed.Missing) }

// asksForRates is the end of the key of a sentence that only names what is left out, because a warning on the page says
// why and leads to the exchange rates. Without that warning, as for somebody who can only look, the sentence says it.
func (s sheet) asksForRates() string {
	if slices.ContainsFunc(s.Concerns, func(c accounts.Concern) bool { return c.Kind == accounts.NoRate }) {
		return ".short"
	}
	return ""
}

// saysRates reports that the page says above its lists why amounts are left out.
func (s sheet) saysRates(ctx context.Context) bool {
	_, said := standing(ctx, s)
	return s.asksForRates() != "" || s.Opening.Case == accounts.NoRates || len(said) == len(rateless(s.Opening))
}

// freshness is the second sentence. An overdrawn account comes before it: its own sentences say what
// matters today.
func freshness(o accounts.Opening) []design.Sentence {
	switch {
	case o.Case == accounts.OneOverdrawn || o.Counted == 0:
		return nil
	case o.Old == 0:
		return []design.Sentence{design.Say("web.accounts.answer.current")}
	}
	if o.Counted == 1 {
		return []design.Sentence{design.Say("web.accounts.answer.doubt.only")}
	}
	key := "web.accounts.answer.check"
	if o.MostlyOld {
		key = "web.accounts.answer.doubt"
	}
	return []design.Sentence{design.SayCount(key, o.Old,
		design.Word("count", design.CountText(o.Old)), design.Word("total", design.CountText(o.Counted)))}
}

// leads turns a panel into an action. On the page a link opens it; inside a drawer it takes the
// place of the one that is open.
type leads func(at panel, action widgets.Action) widgets.Action

func panelHref(at panel, action widgets.Action) widgets.Action {
	action.Href = at.href()
	return action
}

func (p *page) inPlace(at panel, action widgets.Action) widgets.Action {
	action.OnClick = func() { p.open(at) }
	return action
}

// rights are what the person can do about a concern, and the day to compare its own with.
type rights struct {
	today    time.Time
	transfer bool
}

func (s sheet) can() rights { return rights{s.Today, s.CanTransfer} }

// attention words a concern. Whoever cannot move the money can look at the transactions.
func attention(ctx context.Context, c accounts.Concern, can rights, lead leads) design.Attention {
	out := need(ctx, c, can.today, lead)
	if c.Kind == accounts.Overdrawn && !can.transfer {
		out.Text = design.Say("web.accounts.standing.overdrawn", design.Word("account", accountName(ctx, c.Account)), design.Figure("amount", design.AmountText(c.Amount), design.Plain))
	}
	if c.Kind.NeedsMoney() && !can.transfer {
		out.Action = widgets.Action{ID: "transactions-" + c.AccountID, Label: kit.Msg("web.accounts.transactions"), Href: pageOf("/transactions", accountKey, c.AccountID)}
	}
	return out
}

// need is the sentence and what settles it. Without a cause or a day the sentence is a shorter one.
func need(ctx context.Context, c accounts.Concern, today time.Time, lead leads) design.Attention {
	account := design.Word("account", accountName(ctx, c.Account))
	amount := design.Figure("amount", design.AmountText(c.Amount), design.Plain)
	cover := cover(c.AccountID, c.Amount)
	out := design.Attention{ID: "need-" + string(c.Kind) + "-" + c.AccountID, Tone: design.Watch}
	act := func(key string) widgets.Action {
		id := "act-" + string(c.Kind)
		if c.AccountID != "" {
			id += "-" + c.AccountID
		}
		return widgets.Action{ID: id, Label: kit.Msg("web.accounts." + key)}
	}
	say := func(key string, parts ...design.Part) {
		out.Text = design.Say("web.accounts.need."+key, append(parts, account, amount)...)
	}
	switch c.Kind {
	case accounts.Overdrawn:
		out.Tone, out.Action = design.Bad, lead(cover, act("transfer"))
		say("overdrawn")
	case accounts.OverLimit:
		out.Tone, out.Action = design.Bad, lead(cover, act("pay"))
		say("overLimit", design.Word("limit", design.AmountText(c.Limit)))
	case accounts.WillRunShort:
		out.Action = lead(cover, act("transfer"))
		day := design.Word("when", design.OnDay(ctx, c.Day, today))
		if c.Cause == "" {
			say("shortly", day)
		} else {
			say("short", day, design.Word("cause", c.Cause))
		}
	case accounts.OtherCurrency:
		out.Action = lead(panel{verb: openVerb, id: c.AccountID}, act("act.look"))
		out.Text = design.SayCount("web.accounts.need.currency", c.Count, account,
			design.Word("count", design.CountText(c.Count)), design.Word("currencies", design.Listed(ctx, c.Missing)))
	case accounts.NoRate:
		out.Action = act("act.rate")
		out.Action.Href = "/settings?view=currencies"
		out.Text = design.SayCount("web.accounts.need.rate", c.Count, design.Word("count", design.CountText(c.Count)), design.Word("currencies", design.Listed(ctx, c.Missing)))
	case accounts.Overbooked:
		out.Action = act("act.goals")
		out.Action.Href = pageOf("/goals", accountKey, c.AccountID)
		if c.BelowZero() {
			say("goals.overdrawn")
		} else {
			say("goals", design.Word("balance", design.AmountText(c.Balance)))
		}
	case accounts.Unfinished:
		out.Action = lead(panel{verb: matchVerb, id: c.AccountID}, act("act.continue"))
		if c.Day.IsZero() {
			say("matching")
		} else {
			say("match", design.Word("day", statementDay(c.Day)))
		}
	case accounts.Spare:
		out.Action = lead(panel{verb: openVerb, id: spareID}, act("act.review"))
		say("spare")
	case accounts.LegacyBill:
		out.Action = lead(panel{verb: moveBillVerb, id: c.AccountID}, act("act.moveBill"))
		out.Text = design.SayCount("web.accounts.need.legacyBill", c.Count, account,
			design.Word("count", design.CountText(c.Count)))
	}
	return out
}

// cover is the form that moves an amount into an account.
func cover(accountID string, amount money.Money) panel {
	at := panel{verb: openVerb, id: transferID, to: accountID}
	if size := absMoney(amount); size.IsPositive() {
		at.amount = money.FormatMinor(size.Amount, currency.Decimals(size.Currency))
	}
	return at
}
