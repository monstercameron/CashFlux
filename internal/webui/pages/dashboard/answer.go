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
	dashboard.Short:      {"web.dashboard.answer.short", "web.dashboard.answer.short.member", design.Bad},
	dashboard.Unknown:    {"web.dashboard.answer.unknown", "web.dashboard.answer.unknown", design.Plain},
}

// opening says what can be spent and what needs somebody now.
func (p *home) opening(ctx context.Context, s sheet) *design.Opening {
	if s.Empty || s.Spendable.State == "" {
		return nil
	}
	urgent, rest := pressing(s.Needs)
	out := &design.Opening{Answer: answer(ctx, s)}
	for _, need := range urgent {
		out.Attention = append(out.Attention, p.attention(ctx, s, need))
	}
	if s.Spendable.State != dashboard.Unknown {
		out.Links = append(out.Links, widgets.Action{ID: "sum", Label: kit.Msg("web.dashboard.sum"), Href: "?open=" + openSum})
	}
	if rest > 0 {
		key := "web.dashboard.look.more"
		if len(urgent) == 0 {
			key = "web.dashboard.look.only"
		}
		label := i18n.Plural(ctx, key, float64(rest), i18n.Int("count", rest))
		out.Links = append(out.Links, widgets.Action{ID: "look", Label: kit.Lit(label), Href: "?open=" + openLook})
	}
	return out
}

func answer(ctx context.Context, s sheet) []design.Sentence {
	money, name := s.Spendable, s.name()
	verdict := verdicts[money.State]
	key, amount := verdict.everyone, money.Lacking
	if name != "" {
		key = verdict.member
	}
	if money.State == dashboard.Fine {
		amount = money.Left.Amount
	}
	owed := money.Bills.Amount
	if all, err := owed.Add(money.Late.Amount); err == nil {
		owed = all
	}
	out := []design.Sentence{design.Say(key,
		design.Figure("amount", design.AmountText(amount), verdict.tone),
		design.Word("day", lastDay(ctx, money.Until, s.Today)), design.Word("member", name),
		design.Word("bills", design.AmountText(owed)), design.Word("cash", design.AmountText(money.Cash.Amount)))}
	switch len(money.Old) {
	case 0:
	case 1:
		out = append(out, unconfirmed(ctx, money.Old[0], s.Today))
	default:
		out = append(out, design.SayCount("web.dashboard.answer.old", len(money.Old)))
	}
	if missing := leftOut(money.Left.Missing); missing != nil {
		out = append(out, *missing)
	}
	if s.Tiles.Failed[dashboard.TileAttention] != nil {
		out = append(out, design.Say("web.dashboard.answer.unchecked"))
	}
	return out
}

func unconfirmed(ctx context.Context, row dashboard.UnconfirmedRow, today time.Time) design.Sentence {
	account := design.Word("account", row.Name)
	if row.Since.IsZero() {
		return design.Say("web.dashboard.answer.never", account)
	}
	return design.Say("web.dashboard.answer.oldOne", account, design.Word("day", design.Day(ctx, dayOf(row.Since, today), today)))
}

// leftOut says which currencies a figure lacks, nil when it lacks none.
func leftOut(currencies []string) *design.Sentence {
	if len(currencies) == 0 {
		return nil
	}
	s := design.Say("web.dashboard.missing", design.Word("currencies", strings.Join(currencies, ", ")))
	return &s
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
