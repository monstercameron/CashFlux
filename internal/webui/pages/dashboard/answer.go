// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// verdict is how the answer is worded, for everyone and for one member.
type verdict struct {
	everyone, member string
	tone             design.Tone
}

var verdicts = map[dashboard.SpendState]verdict{
	dashboard.Fine:       {"web.dashboard.answer.fine", "web.dashboard.answer.fine.member", design.Plain},
	dashboard.Spent:      {"web.dashboard.answer.spent", "web.dashboard.answer.spent.member", design.Plain},
	dashboard.GoalsShort: {"web.dashboard.answer.goals", "web.dashboard.answer.goals.member", design.Watch},
	dashboard.AsideShort: {"web.dashboard.answer.aside", "web.dashboard.answer.aside.member", design.Watch},
	dashboard.KeepShort:  {"web.dashboard.answer.keep", "web.dashboard.answer.keep", design.Watch},
	dashboard.Short:      {"web.dashboard.answer.short", "web.dashboard.answer.short.member", design.Bad},
	dashboard.Unknown:    {"web.dashboard.answer.unknown", "web.dashboard.answer.unknown", design.Plain},
}

// opening says what can be spent, and keeps the link to everything waiting below visible on phones too.
func (p *home) opening(ctx context.Context, s sheet) *design.Opening {
	if s.Empty && s.CanEdit {
		return invitation()
	}
	if s.Empty || s.Spendable.State == "" {
		return nil
	}
	out := &design.Opening{Answer: answer(ctx, s)}
	if s.Setup.AllArchived {
		out.Answer = []design.Sentence{design.Say("web.dashboard.answer.archived")}
		if s.CanEdit {
			out.Links = []widgets.Action{
				{ID: "back", Label: kit.Msg("web.dashboard.act.back"), Href: "/accounts?archived=1"},
				{ID: "account", Label: kit.Msg("web.dashboard.setup.account"), Href: addAccount},
			}
		}
	}
	if s.Spendable.State == dashboard.Unknown && len(s.Spendable.Cash.Missing)+len(s.Spendable.Overdrawn.Missing) > 0 && s.CanEdit {
		out.Links = append(out.Links, widgets.Action{ID: "rate", Label: kit.Msg("web.dashboard.act.rate"), Href: addRate})
	}
	if len(s.Spendable.Old) > 0 && s.CanEdit {
		out.Links = append(out.Links, widgets.Action{ID: "balances", Label: kit.Msg("web.dashboard.act.balances"), Href: s.address("/accounts?open=confirm", "")})
	}
	if len(s.Needs) > 0 {
		out.Links = append(out.Links, lookLink(ctx, "web.dashboard.look.only", len(s.Needs)))
	}
	return out
}

// lookLink opens the list of everything worth a look.
func lookLink(ctx context.Context, key string, count int) widgets.Action {
	return widgets.Action{ID: "look", Label: kit.Lit(design.Plural(ctx, key, count)), Href: "?open=" + openLook}
}

func answerKey(m dashboard.Spendable, member, hasLate bool) string {
	verdict := verdicts[m.State]
	switch m.State {
	case dashboard.GoalsShort:
		if hasLate {
			if member {
				return "web.dashboard.answer.goals.late.member"
			}
			return "web.dashboard.answer.goals.late"
		}
	case dashboard.KeepShort:
		if hasLate {
			return "web.dashboard.answer.keep.late"
		}
	case dashboard.Short:
		if m.Overdrawn.Amount.IsPositive() {
			if m.BillsTotal.IsPositive() {
				if member {
					return "web.dashboard.answer.short.overdrawn.member"
				}
				return "web.dashboard.answer.short.overdrawn"
			}
			if member {
				return "web.dashboard.answer.short.onlyOverdrawn.member"
			}
			return "web.dashboard.answer.short.onlyOverdrawn"
		}
	case dashboard.AsideShort:
		if m.Overdrawn.Amount.IsPositive() {
			if m.BillsTotal.IsPositive() {
				if member {
					return "web.dashboard.answer.aside.overdrawn.member"
				}
				return "web.dashboard.answer.aside.overdrawn"
			}
			if member {
				return "web.dashboard.answer.aside.onlyOverdrawn.member"
			}
			return "web.dashboard.answer.aside.onlyOverdrawn"
		}
	}
	if member {
		return verdict.member
	}
	return verdict.everyone
}

func answer(ctx context.Context, s sheet) []design.Sentence {
	money, name := s.Spendable, s.name()
	verdict := verdicts[money.State]
	hasLate := s.Late.Count > 0 || money.LateCount > 0
	key, amount := answerKey(money, name != "", hasLate), money.Lacking
	if money.State == dashboard.Fine {
		amount = money.Left.Amount
	}
	if missing := design.Together(money.Cash.Missing, money.Overdrawn.Missing); money.State == dashboard.Unknown && len(missing) > 0 {
		return []design.Sentence{design.Say("web.dashboard.answer.noRate", design.Word("currencies", design.Listed(ctx, missing)))}
	}
	owed := money.BillsTotal
	out := []design.Sentence{design.Say(key,
		design.Figure("amount", design.AmountText(amount), verdict.tone),
		design.Word("day", lastDay(ctx, money.Until, s.Today)), design.Word("member", name),
		design.Word("overdrawn", design.AmountText(money.Overdrawn.Amount)),
		design.Word("bills", design.AmountText(owed)), design.Word("cash", design.AmountText(money.Cash.Amount)))}
	if after := money.After; after != nil {
		out = append(out, afterPeriod(ctx, *after, s.Today))
	}
	if money.State != dashboard.Unknown && money.CardsOwed.Amount.IsPositive() {
		out = append(out, design.Say("web.dashboard.answer.cards"))
	}
	switch len(money.Old) {
	case 0:
	case 1:
		out = append(out, unconfirmed(ctx, money.Old[0], s.Today))
	default:
		out = append(out, design.SayCount("web.dashboard.answer.old", len(money.Old)))
	}
	missingCodes := money.Left.Missing
	if money.After != nil && money.After.Count > 1 && len(money.After.Total.Missing) > 0 {
		missingCodes = design.Together(missingCodes, money.After.Total.Missing)
	}
	if missing := leftOut(ctx, missingCodes); missing != nil {
		out = append(out, *missing)
	}
	if s.Tiles.Failed[dashboard.TileAttention] != nil {
		out = append(out, design.Say("web.dashboard.answer.unchecked"))
	}
	return out
}

func afterPeriod(ctx context.Context, after dashboard.ComingAfter, today time.Time) design.Sentence {
	if first := after.First; after.Count == 1 {
		return design.DueSentence(ctx, design.LatePayment{BillID: first.ID, Name: first.Name, ToDebt: first.RecurringID == "", Day: first.Due, Amount: first.Amount}, today)
	}
	day := design.Word("day", design.Day(ctx, after.First.Due, today))
	name := design.Word("name", after.First.Name)
	return design.SayCount("web.dashboard.answer.afterMany", after.Count-1, name,
		design.Word("amount", design.AmountText(after.Total.Amount)), day)
}

func unconfirmed(ctx context.Context, row dashboard.UnconfirmedRow, today time.Time) design.Sentence {
	account := design.Word("account", row.Name)
	if row.Since.IsZero() {
		return design.Say("web.dashboard.answer.never", account)
	}
	return design.Say("web.dashboard.answer.oldOne", account, design.Word("day", design.Day(ctx, dayOf(row.Since, today), today)))
}

// leftOut says which currencies a figure lacks, nil when it lacks none.
func leftOut(ctx context.Context, currencies []string) *design.Sentence {
	if len(currencies) == 0 {
		return nil
	}
	s := design.Say("web.dashboard.missing", design.Word("currencies", design.Listed(ctx, currencies)))
	return &s
}

// joined connects names with the localized list separator.
func joined(ctx context.Context, items []string) string {
	return strings.Join(items, i18n.T(ctx, "web.dashboard.sep"))
}

// lastDay writes the last day that counts, to follow the word "until".
func lastDay(ctx context.Context, day, today time.Time) string {
	if day.Equal(today) {
		return i18n.T(ctx, "web.dashboard.endOfToday")
	}
	return design.Day(ctx, day, today)
}

// dayOf returns the day of a moment in the form the kernel writes days, for design.Day.
func dayOf(moment, today time.Time) time.Time {
	year, month, day := moment.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, today.Location())
}
