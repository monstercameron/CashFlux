// SPDX-License-Identifier: MIT

package dashboard

import (
	"cmp"
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// sayings are the ends of the keys that say what a view comes to, by the case that the kernel picked.
var sayings = map[transactions.Case]string{
	transactions.SpentAndIn: "both", transactions.FoundBoth: "both",
	transactions.OnlySpent: "out", transactions.FoundSpent: "out", transactions.OneBudget: "out", transactions.OneEvent: "out",
	transactions.OnlyIn: "in", transactions.OnlyInKnown: "in", transactions.FoundIn: "in",
	transactions.CameBack: "back", transactions.FoundBack: "back",
	transactions.CameBackKnown: "back-only", transactions.FoundBackKnown: "back-only",
	transactions.OnlyMoved: "moved", transactions.OneAccount: "flow",
}

// comesTo says what the transactions of a view come to.
func comesTo(a transactions.Answer) *design.Sentence {
	amount := func(name string, total kernel.Total, tone design.Tone) design.Part {
		return design.Figure(name, design.AmountText(total.Amount), tone)
	}
	parts := []design.Part{
		design.Word("number", design.CountText(a.Count)), amount("spent", a.Spent, design.Plain), amount("in", a.In, design.Good),
		amount("out", a.Out, design.Plain), amount("back", a.Back, design.Good), amount("moved", a.Moved, design.Plain),
	}
	key := sayings[a.Case]
	if a.Case == transactions.OneBudget || a.Case == transactions.OneEvent {
		switch {
		case a.Count > 0 && a.Count <= a.Uncounted:
			key = "" // nothing listed counts yet, same as Transactions
		case !a.Back.Amount.IsZero() && len(a.Spent.Missing) > 0:
			key = "back-only"
		case !a.Back.Amount.IsZero():
			key = "back"
		case a.Spent.Amount.IsZero() && len(a.Spent.Missing) > 0:
			key = "" // nothing has an exchange rate, and that is not the same as nothing spent
		}
	}
	if a.Case == transactions.OneAccount && a.Balance != nil {
		holds := "web.dashboard.view.holds"
		switch {
		case a.Owed:
			holds = "web.dashboard.view.owes"
		case a.Favor:
			holds = "web.dashboard.view.favor"
		case a.Overdrawn:
			holds = "web.dashboard.view.overdrawn"
		case a.Worth:
			holds = "web.dashboard.view.worth"
		}
		says := design.Say(holds, append(parts, design.Figure("balance", design.AmountText(*a.Balance), design.Plain))...)
		return &says
	}
	says := design.SayCount("web.dashboard.view."+cmp.Or(key, "found"), a.Count, parts...)
	return &says
}

// daysOf says which days a view is about.
func daysOf(ctx context.Context, a transactions.Answer, today time.Time) *design.Sentence {
	from, to := a.From, a.To
	if to.IsZero() {
		to = today
	}
	name := func(day time.Time, alone bool) string {
		if from.Year() != to.Year() && !from.IsZero() {
			return design.DateText(day, design.DayFull)
		}
		if alone {
			return design.DayAlone(ctx, day, today)
		}
		return design.Day(ctx, day, today)
	}
	month := design.DateText(from, design.MonthName)
	if from.Year() != today.Year() {
		month = design.Month(from)
	}
	key := "all"
	switch {
	case a.Span == transactions.SoFar || a.Span == transactions.OneMonth:
		key = string(a.Span)
	case a.Span == transactions.Between && from.IsZero():
		key = "until"
	case a.Span == transactions.Between && from.Equal(to):
		key = "day"
	case a.Span == transactions.Between:
		key = "range"
	}
	says := design.Say("web.dashboard.view.days."+key, design.Word("month", month), design.Word("from", name(from, false)), design.Word("to", name(to, false)))
	return &says
}

// besides is what the sentence leaves out, so that nobody takes it for everything.
func besides(ctx context.Context, a transactions.Answer) *design.Sentence {
	switch a.Also {
	case transactions.AlsoNoRate:
		return leftOut(ctx, a.Missing)
	case transactions.AlsoParts:
		says := design.Say("web.dashboard.view.parts")
		return &says
	case transactions.AlsoLeftOut, transactions.AlsoLater:
		key := "web.dashboard.view." + string(a.Also)
		if a.Count > 0 && a.AlsoCount == a.Count {
			key += ".all"
		}
		says := design.SayCount(key, a.AlsoCount, design.Word("number", design.CountText(a.AlsoCount)))
		return &says
	}
	return nil
}
