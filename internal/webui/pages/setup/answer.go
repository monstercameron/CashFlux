// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// opening says what is known by now, or what is missing.
func (g *guide) opening(ctx context.Context, t *rx.Track) *design.Opening {
	page, _ := g.data.Get(t)
	if !asking(page) {
		return nil
	}
	step := g.step(t)
	if step == "" {
		key := "web.setup.all"
		if slices.ContainsFunc(page.Steps, func(s setup.StepState) bool { return s.Skipped }) {
			key = "web.setup.all.later"
		}
		return &design.Opening{Answer: []design.Sentence{design.Say(key)}}
	}
	out := &design.Opening{Answer: g.answer(ctx, t, page, step)}
	done := stateOf(page, step).Done
	if step == setup.Accounts && done {
		out.Links = append(out.Links, widgets.Action{ID: "file", Label: kit.Msg("web.setup.accounts.file"), Href: "/documents?open=new"})
	}
	if !done {
		label := kit.Msg("web.setup.skip")
		if step == setup.People && len(page.People) > 0 {
			label = kit.Msg("web.setup.people.alone")
		}
		out.Links = append(out.Links, widgets.Action{ID: "skip", Label: label, OnClick: g.skip(step)})
	}
	return out
}

func (g *guide) answer(ctx context.Context, t *rx.Track, page setup.Page, step setup.Step) []design.Sentence {
	known := stateOf(page, step).Done
	switch step {
	case setup.Currency:
		if known {
			return say("web.setup.currency.known", design.Figure("currency", currencyName(page.Currency), design.Plain))
		}
	case setup.Accounts:
		if books, ok := g.accounts.Get(t); ok && known && books.Opening.Case != accounts.NoAccounts {
			return accountsAnswer(books.Opening)
		}
	case setup.People:
		if len(page.People) == 1 {
			return say("web.setup.people.one", design.Word("name", page.People[0].Name))
		}
		if known {
			return []design.Sentence{design.SayCount("web.setup.people.known", len(page.People))}
		}
	default:
		if items := regulars(page, step); len(items) > 0 {
			next := items[0]
			return []design.Sentence{design.SayCount("web.setup."+string(step)+".known", len(items), design.Word("name", next.Name),
				design.Figure("amount", design.AmountText(next.Amount), design.Plain), design.Word("day", design.Day(ctx, next.Next, page.Today)))}
		}
	}
	return say("web.setup." + string(step) + ".ask")
}

func say(key string, parts ...design.Part) []design.Sentence {
	return []design.Sentence{design.Say(key, parts...)}
}

// accountsAnswer names what there is and what is owed in words, never with a minus.
func accountsAnswer(o accounts.Opening) []design.Sentence {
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
	if len(missing) == 0 {
		return out
	}
	slices.Sort(missing)
	return append(out, design.Say("web.setup.accounts.partial", design.Word("currencies", strings.Join(slices.Compact(missing), ", "))))
}
