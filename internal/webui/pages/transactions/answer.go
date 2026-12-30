// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// answerSubject names what the answer is about without its month or year, so turning those keeps the
// held height while switching to Review, an account or a search drops it.
func answerSubject(l look) string {
	words := l.values()
	words.Del(monthKey)
	words.Del(yearKey)
	if words.Get(monthsKey) == thisMonth { // what the arrows write for the current month of a bill
		words.Del(monthsKey)
	}
	return words.Encode()
}

// opening says what the listed transactions come to, and what needs a decision. Nothing to list has
// no answer: the empty view speaks for it.
func (p *ledger) opening(ctx context.Context, s sheet) *design.Opening {
	if s.look.layout == reviewing {
		return p.reviewOpening(s)
	}
	out := &design.Opening{Answer: answer(ctx, s)}
	if s.About != nil {
		page := map[transactions.AboutKind]string{
			transactions.AboutAccount: "/accounts",
			transactions.AboutBudget:  "/budgets",
			transactions.AboutBill:    "/recurring",
			transactions.AboutEvent:   "/events",
		}[s.About.Kind]
		out.Links = []widgets.Action{{ID: "about", Label: kit.Msg("web.transactions.about." + string(s.About.Kind)), Href: page + "?open=" + url.QueryEscape(s.About.ID)}}
	}
	if id := s.look.view().ImportID; id != "" && s.CanEdit {
		out.Links = append(out.Links, widgets.Action{ID: "take-back", Label: kit.Msg("web.transactions.takeBack"), Href: "/documents?takeback=" + url.QueryEscape(id)})
	}
	if s.Sorted > 0 {
		out.Links = append(out.Links, widgets.Action{ID: "sorted", Label: kit.Lit(design.Plural(ctx, "web.transactions.byItself", s.Sorted)), OnClick: p.sorted})
	}
	for _, concern := range s.Concerns {
		out.Attention = append(out.Attention, p.attention(ctx, concern, s.CanEdit))
	}
	return out
}

func answer(ctx context.Context, s sheet) []design.Sentence {
	a := s.Answer
	spent, in, out := figure("spent", a.Spent, design.Bad), figure("in", a.In, design.Good), figure("out", a.Out, design.Bad)
	back, moved := figure("back", a.Back, design.Good), figure("moved", a.Moved, design.Plain)
	count := design.Figure("count", design.CountText(a.Count), design.Plain)
	name := design.Word("name", "")
	if s.About != nil {
		name.Text = s.About.Name
	}
	found := design.SayCount("web.transactions.found", a.Count, count)
	var said []design.Sentence
	alsoSuffix := ""
	switch a.Case {
	case transactions.NothingListed, transactions.Uncounted:
		if a.Case == transactions.NothingListed {
			return nil
		}
		said, alsoSuffix = append(said, found), ".of"
	case transactions.SpentAndIn, transactions.OnlySpent, transactions.OnlyIn, transactions.OnlyInKnown, transactions.InAndBack, transactions.CameBack, transactions.CameBackKnown, transactions.OnlyMoved:
		key, days := span(ctx, a, s.Today)
		said = append(said, design.Say("web.transactions.answer."+string(a.Case)+key, append(days, spent, in, back, moved)...))
	case transactions.OneAccount:
		said = append(said, holding(a, name, in, out))
	case transactions.OneBudget, transactions.OneEvent:
		if a.Count <= a.Uncounted {
			said, alsoSuffix = append(said, found), ".of"
			break
		}
		shown := a.Count - a.Uncounted
		key := "web.transactions.answer." + string(a.Case)
		switch {
		case a.Case == transactions.OneEvent && !a.Back.Amount.IsZero() && len(a.Spent.Missing) > 0:
			key += ".back-only"
		case a.Case == transactions.OneEvent && !a.Back.Amount.IsZero():
			key += ".back"
		case a.Spent.Amount.IsZero() && len(a.Spent.Missing) > 0:
			key += ".noRate"
		}
		said = append(said, design.SayCount(key, shown, design.Figure("count", design.CountText(shown), design.Plain), name, spent, back))
		if a.Case == transactions.OneBudget && a.Aside != nil && !a.Aside.IsZero() {
			said = append(said, design.Say("web.transactions.answer.aside", design.Figure("amount", design.AmountText(*a.Aside), design.Plain)))
		}
	case transactions.Found, "":
		said, alsoSuffix = append(said, found), ".of"
	default:
		// Only what was spent on them has a plural, "on it" and "on them".
		said, alsoSuffix = append(said, found, design.SayCount("web.transactions."+string(a.Case), a.Count, spent, in, back)), ".of"
	}
	if a.Case != transactions.OneAccount && a.Case != transactions.OneBudget && a.Case != transactions.OneEvent {
		if a.Net != nil {
			switch {
			case a.Net.IsPositive():
				said = append(said, design.Say("web.transactions.answer.net.ahead", design.Figure("net", design.AmountText(*a.Net), design.Good)))
			case a.Net.IsNegative():
				said = append(said, design.Say("web.transactions.answer.net.behind", design.Figure("net", design.AmountText(a.Net.Abs()), design.Bad)))
			default:
				said = append(said, design.Say("web.transactions.answer.net.even"))
			}
		}
		if a.Case != transactions.OnlyMoved && !a.Moved.Amount.IsZero() {
			said = append(said, design.Say("web.transactions.answer.alsoMoved", moved))
		}
	}
	return append(said, alsoSaid(ctx, s, alsoSuffix)...)
}

func alsoSaid(ctx context.Context, s sheet, alsoSuffix string) []design.Sentence {
	a := s.Answer
	suffixFor := func(n int) string {
		if alsoSuffix == ".of" && a.Count > 0 && n == a.Count {
			return ".all"
		}
		return alsoSuffix
	}
	var said []design.Sentence
	namedLeft, namedLater := 0, 0
	switch a.Also {
	case transactions.AlsoNoRate:
		if !slices.ContainsFunc(s.Concerns, func(c transactions.Concern) bool { return c.Kind == transactions.ConcernNoRate }) {
			said = append(said, design.Say("web.transactions.also.rate", design.Word("currencies", design.Listed(ctx, a.Missing))))
		}
	case transactions.AlsoParts:
		said = append(said, design.Say("web.transactions.also.parts"))
	case transactions.AlsoLeftOut:
		said = append(said, design.SayCount("web.transactions.also.left"+suffixFor(a.AlsoCount), a.AlsoCount, design.Figure("count", design.CountText(a.AlsoCount), design.Plain)))
		namedLeft = a.AlsoCount
	case transactions.AlsoLater:
		said = append(said, design.SayCount("web.transactions.also.later"+suffixFor(a.AlsoCount), a.AlsoCount, design.Figure("count", design.CountText(a.AlsoCount), design.Plain)))
		namedLater = a.AlsoCount
	}
	if restLeft := a.LeftOut - namedLeft; a.Case != transactions.OneAccount && restLeft > 0 {
		said = append(said, design.SayCount("web.transactions.also.left"+suffixFor(restLeft), restLeft, design.Figure("count", design.CountText(restLeft), design.Plain)))
	}
	if restLater := a.Later - namedLater; restLater > 0 {
		said = append(said, design.SayCount("web.transactions.also.later"+suffixFor(restLater), restLater, design.Figure("count", design.CountText(restLater), design.Plain)))
	}
	if rest := a.Uncounted - max(namedLeft, a.LeftOut) - max(namedLater, a.Later); a.Case != transactions.OneAccount && rest > 0 {
		said = append(said, design.SayCount("web.transactions.also.uncounted"+suffixFor(rest), rest, design.Figure("count", design.CountText(rest), design.Plain)))
	}
	return said
}

func figure(name string, total kernel.Total, tone design.Tone) design.Part {
	return design.Figure(name, design.AmountText(total.Amount), tone)
}

func holding(a transactions.Answer, name, in, out design.Part) design.Sentence {
	if a.Balance == nil {
		return design.Say("web.transactions.answer.flow", name, in, out)
	}
	key := "web.transactions.answer.holds"
	switch {
	case a.Owed:
		key = "web.transactions.answer.owes"
	case a.Favor:
		key = "web.transactions.answer.favor"
	case a.Overdrawn:
		key = "web.transactions.answer.overdrawn"
	case a.Worth:
		key = "web.transactions.answer.worth"
	}
	return design.Say(key, name, design.Figure("balance", design.AmountText(*a.Balance), design.Plain), in, out)
}

// span is the end of the key for the days of an answer, and the days themselves.
func span(ctx context.Context, a transactions.Answer, today time.Time) (string, []design.Part) {
	switch a.Span {
	case transactions.SoFar, transactions.OneMonth:
		return "." + string(a.Span), []design.Part{design.Word("month", monthName(a.From, today))}
	case transactions.Between:
		to := a.To
		if to.IsZero() {
			to = today
		}
		from, until := ends(ctx, design.Day, a.From, to, today)
		last := design.Word("to", until)
		if a.From.Equal(to) {
			return ".day", []design.Part{design.Word("day", capital(design.OnDay(ctx, to, today)))}
		}
		if a.From.IsZero() {
			return ".until", []design.Part{last}
		}
		return ".range", []design.Part{design.Word("from", from), last}
	}
	return ".all", nil
}

// ends are the first and the last day of a span, as day writes them: design.Day or design.DayAlone. In two different years both say theirs: "Jan 12,
// 2022 to Dec 4" would read as the December of 2022.
func ends(ctx context.Context, write func(ctx context.Context, day, today time.Time) string, from, to, today time.Time) (first, last string) {
	apart := !from.IsZero() && !to.IsZero() && from.Year() != to.Year()
	name := func(day time.Time) string {
		text := write(ctx, day, today)
		// The year goes to what ends with the short form, with or without an article before it.
		if short := strings.ReplaceAll(design.DateText(day, design.DayShort), " ", "\u00a0"); apart && strings.HasSuffix(text, short) {
			return strings.TrimSuffix(text, short) + strings.ReplaceAll(design.DateText(day, design.DayFull), " ", "\u00a0")
		}
		return text
	}
	return name(from), name(to)
}

// monthName leaves out the year while there is no doubt about it.
func monthName(month, today time.Time) string {
	if month.Year() == today.Year() {
		return design.DateText(month, design.MonthName)
	}
	return design.Month(month)
}

func (p *ledger) attention(ctx context.Context, concern transactions.Concern, canEdit bool) design.Attention {
	key := "web.transactions.alert." + string(concern.Kind)
	out := design.Attention{ID: string(concern.Kind), Tone: design.Watch, Action: widgets.Action{ID: string(concern.Kind), Label: kit.Msg(key + ".do")}}
	out.Text = design.SayCount(key, concern.Count, design.Word("currencies", design.Listed(ctx, concern.Missing)))
	switch concern.Kind {
	case transactions.ConcernLimit:
		out.ID += concern.View.ID
		parts := []design.Part{design.Word("view", concern.View.Name), figure("spent", concern.Spent, design.Watch)}
		if limit := concern.View.Limit; limit != nil {
			parts = append(parts, design.Word("limit", design.AmountText(*limit)))
		}
		textKey := key
		if len(concern.Spent.Missing) > 0 {
			textKey = key + ".missing"
			parts = append(parts, design.Word("currencies", design.Listed(ctx, concern.Spent.Missing)))
		}
		out.Text = design.Say(textKey, parts...)
		if !canEdit {
			out.Action.OnClick = func() { p.show(words(concern.View.View)) }
			break
		}
		out.Action.Label = kit.Msg("web.transactions.alert.limit.remove")
		out.Action.OnClick = func() {
			p.run(ctx, "web.transactions.did.limit", func(ctx context.Context) (kernel.Receipt, error) { return p.area.RemoveLimit(ctx, concern.View.ID) })
		}
	case transactions.ConcernWaiting:
		// Only what to do first. The review behind the button has the rest, by its reasons.
		if len(concern.Tiers) > 0 {
			first := concern.Tiers[0]
			out.Text = design.SayCount(key+"."+string(first.Kind), first.Count)
		}
		out.Action.OnClick = p.review
	case transactions.ConcernTwice:
		out.Action.Href = "/duplicates"
	case transactions.ConcernNoRate, transactions.ConcernUncompared:
		if !canEdit {
			out.Action = widgets.Action{}
			break
		}
		out.Action.Href = "/settings?view=currencies"
	}
	return out
}
