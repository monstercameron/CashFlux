// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// verdict is how the answer is worded.
type verdict struct {
	key  string
	tone design.Tone
}

var verdicts = map[dashboard.SpendState]verdict{
	dashboard.Fine:       {"web.dashboard.answer.fine", design.Plain},
	dashboard.Spent:      {"web.dashboard.answer.spent", design.Plain},
	dashboard.GoalsShort: {"web.dashboard.answer.goals", design.Watch},
	dashboard.Short:      {"web.dashboard.answer.short", design.Bad},
	dashboard.Unknown:    {"web.dashboard.answer.unknown", design.Plain},
}

// opening says what can be spent.
func opening(ctx context.Context, s dashboard.Page) *design.Opening {
	if s.Empty || s.Spendable.State == "" {
		return nil
	}
	return &design.Opening{Answer: answer(ctx, s)}
}

func answer(ctx context.Context, s dashboard.Page) []design.Sentence {
	money := s.Spendable
	verdict := verdicts[money.State]
	amount := money.Lacking
	if money.State == dashboard.Fine {
		amount = money.Left.Amount
	}
	out := []design.Sentence{design.Say(verdict.key,
		design.Figure("amount", design.AmountText(amount), verdict.tone),
		design.Word("day", lastDay(ctx, money.Until, s.Today)),
		design.Word("bills", design.AmountText(money.Bills.Amount)), design.Word("cash", design.AmountText(money.Cash.Amount)))}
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
