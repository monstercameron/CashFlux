// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// opening says what is known by now, or what is missing.
func (g *guide) opening(ctx context.Context, t *rx.Track) *design.Opening {
	page, _ := g.data.Get(t)
	if page.Sample && page.CanEdit {
		return &design.Opening{Answer: append(say("web.setup.sample.title"), whatGoes(page.Own)...)}
	}
	if !asking(page) {
		return nil
	}
	step := g.step(t)
	if step == "" {
		return &design.Opening{Answer: g.withoutLoss(append(g.spending(ctx, t, page), nothingLeft(page)...))}
	}
	out := &design.Opening{Answer: g.answer(ctx, t, page, step)}
	switch {
	case step != setup.Accounts:
	case stateOf(page, step).Done:
		out.Links = []widgets.Action{{ID: "file", Label: kit.Msg("web.setup.accounts.file"), Href: "/documents?open=new"}}
	case page.CurrencyFixed:
		out.Links = []widgets.Action{{ID: "currency", Label: kit.Msg("web.setup.currency.change"), Href: mainCurrency}}
	}
	return out
}

func nothingLeft(page setup.Page) []design.Sentence {
	if slices.ContainsFunc(page.Steps, func(s setup.StepState) bool { return s.Skipped }) {
		return say("web.setup.all.later")
	}
	return say("web.setup.all")
}

// withoutLoss adds that nothing is kept, for as long as that is so. Nobody should type in a household
// and find it gone.
func (g *guide) withoutLoss(said []design.Sentence) []design.Sentence {
	if g.area.Kept() {
		return said
	}
	return append(said, design.Say("web.setup.notKept"))
}

func (g *guide) answer(ctx context.Context, t *rx.Track, page setup.Page, step setup.Step) []design.Sentence {
	known := stateOf(page, step).Done
	ask := say("web.setup." + string(step) + ".ask")
	switch step {
	case setup.Accounts:
		if books, ok := g.accounts.Get(t); ok && known && books.Opening.Case != accounts.NoAccounts {
			return g.accountsKnown(ctx, t, page, books.Opening)
		}
		if !known && page.CurrencyFixed {
			ask = append(ask, design.Say("web.setup.currency.fixed", design.Word("currency", currencyName(ctx, page.Currency))))
		}
		return g.withoutLoss(ask)
	case setup.Categories:
		if known {
			return []design.Sentence{design.SayCount("web.setup.categories.known", stateOf(page, step).Count)}
		}
		return ask
	case setup.People:
		if len(page.People) == 1 {
			return say("web.setup.people.one", design.Word("name", page.People[0].Name))
		}
		if known {
			return []design.Sentence{design.SayCount("web.setup.people.known", len(page.People))}
		}
		return ask
	}
	items := regulars(page, step)
	if len(items) == 0 {
		return ask
	}
	next := items[0]
	due := design.SayCount(design.Passed("web.setup."+string(step)+".known", next.Next, page.Today), len(items), design.Word("name", next.Name),
		design.Figure("amount", design.AmountText(next.Amount), design.Plain), design.Word("day", design.Day(ctx, next.Next, page.Today)))
	if step == setup.Bills {
		s, _ := g.spend.Get(t)
		showAfter := s.After != nil && (s.After.Count > 1 || s.After.First.Name != next.Name)
		return append(g.spendingNote(ctx, t, page, showAfter), due)
	}
	return []design.Sentence{due}
}

// spending is the figure of Home with what it means here: while there are no bills it is more than
// the truth, and says so. It is empty while no account holds money to spend.
func (g *guide) spending(ctx context.Context, t *rx.Track, page setup.Page) []design.Sentence {
	return g.spendingNote(ctx, t, page, true)
}

func (g *guide) spendingNote(ctx context.Context, t *rx.Track, page setup.Page, showAfter bool) []design.Sentence {
	s, ok := g.spend.Get(t)
	if !ok || s.State == dashboard.Unknown || s.Cash.Amount.IsZero() && len(s.Cash.Missing) > 0 {
		return nil
	}
	key, amount, tone := "web.setup.spend."+string(s.State), s.Lacking, design.Watch
	switch s.State {
	case dashboard.Fine:
		amount, tone = s.Left.Amount, design.Plain
		if len(page.Bills) == 0 {
			key += ".beforeBills"
		}
	case dashboard.Short:
		tone = design.Bad
	}
	out := say(key, design.Figure("amount", design.AmountText(amount), tone), design.Word("day", lastDay(ctx, s.Until, page.Today)))
	if showAfter && s.After != nil {
		out = append(out, afterPeriod(ctx, *s.After, page.Today))
	}
	missing := s.Left.Missing
	if showAfter && s.After != nil && s.After.Count > 1 && len(s.After.Total.Missing) > 0 {
		missing = slices.Concat(missing, s.After.Total.Missing)
	}
	return append(out, leavesOut(ctx, missing)...)
}

func afterPeriod(ctx context.Context, after dashboard.ComingAfter, today time.Time) design.Sentence {
	if first := after.First; after.Count == 1 {
		return design.DueSentence(ctx, design.LatePayment{BillID: first.ID, Name: first.Name, ToDebt: first.RecurringID == "", Day: first.Due, Amount: first.Amount}, today)
	}
	day := design.Word("day", design.Day(ctx, after.First.Due, today))
	name := design.Word("name", after.First.Name)
	return design.SayCount("web.setup.spend.afterMany", after.Count-1, name,
		design.Word("amount", design.AmountText(after.Total.Amount)), day)
}

// lastDay writes the last day that counts, to follow the word "until".
func lastDay(ctx context.Context, day, today time.Time) string {
	if day.Equal(today) {
		return i18n.T(ctx, "web.setup.spend.today")
	}
	return design.Day(ctx, day, today)
}

// accountsKnown says what can be spent, and what there is where that is something else.
func (g *guide) accountsKnown(ctx context.Context, t *rx.Track, page setup.Page, o accounts.Opening) []design.Sentence {
	spending, there := g.spending(ctx, t, page), accountsAnswer(ctx, o)
	switch {
	case len(spending) == 0:
		return there
	case o.Case == accounts.CashOnly && len(page.Bills) == 0:
		return spending
	}
	return append(spending, there[0])
}

func say(key string, parts ...design.Part) []design.Sentence {
	return []design.Sentence{design.Say(key, parts...)}
}

// accountsAnswer names what there is and what is owed in words, never with a minus.
func accountsAnswer(ctx context.Context, o accounts.Opening) []design.Sentence {
	figure := func(name string, total kernel.Total) design.Part {
		return design.Figure(name, design.AmountText(total.Amount), design.Plain)
	}
	key, missing := "web.setup.accounts.is."+string(o.Case), o.Cash.Missing
	var out []design.Sentence
	switch o.Case {
	case accounts.OneOverdrawn:
		out = say(key, design.Word("account", o.Account), design.Figure("amount", design.AmountText(o.Short), design.Bad))
	case accounts.CashAndCards:
		missing = append(slices.Clone(missing), o.Cards.Missing...)
		out = say(key, figure("cash", o.Cash), figure("cards", o.Cards))
	case accounts.CashOnly:
		out = say(key, figure("cash", o.Cash))
	case accounts.OnlyOwned:
		missing, out = o.Owned.Missing, say(key, figure("amount", o.Owned))
	case accounts.OnlyOwed:
		missing, out = o.Owed.Missing, say(key, figure("amount", o.Owed))
	default:
		return say("web.setup.accounts.is.noRates")
	}
	return append(out, leavesOut(ctx, missing)...)
}

// leavesOut names the currencies that a figure lacks.
func leavesOut(ctx context.Context, missing []string) []design.Sentence {
	if len(missing) == 0 {
		return nil
	}
	codes := design.Together(missing)
	return say("web.setup.accounts.partial", design.Word("currencies", strings.Join(codes, i18n.T(ctx, "web.setup.sep"))))
}
