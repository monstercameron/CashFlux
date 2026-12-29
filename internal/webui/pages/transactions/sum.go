// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// summed is what a sum was asked for: the list, and the ids of the chosen rows.
type summed struct {
	look look
	ids  string
}

// sumOf says what the chosen rows come to. While the next sum is worked out it says nothing, because the
// last one no longer fits the count beside it.
func (p *ledger) sumOf(ctx context.Context, chosen *design.Selection) rx.Getter[string] {
	asked := func(t *rx.Track) summed {
		ids := chosen.IDs(t)
		if len(ids) == 0 {
			return summed{}
		}
		return summed{p.look(t), strings.Join(ids, "\n")}
	}
	type answered struct {
		summed
		transactions.Answer
	}
	data := design.ReadBy(ctx, asked, func(ctx context.Context, by summed) (answered, error) {
		if by.ids == "" {
			return answered{summed: by}, nil
		}
		sum, err := p.area.Sum(ctx, p.view(), strings.Split(by.ids, "\n"))
		return answered{by, sum}, err
	})
	return func(t *rx.Track) string {
		now := asked(t)
		if now.ids == "" {
			return ""
		}
		got, ok := data.Get(t)
		if !ok || got.summed != now {
			return ""
		}
		return sumText(ctx, got.Answer)
	}
}

// sumText is a sum in a few words, such as "$395.63 spent, $1,088.00 came in".
func sumText(ctx context.Context, sum transactions.Answer) string {
	var out []string
	add := func(key string, total kernel.Total) {
		out = append(out, i18n.T(ctx, "web.transactions.sum."+key, i18n.Str("amount", design.FullAmount(total.Amount))))
	}
	switch sum.Case {
	case transactions.SpentAndIn, transactions.FoundBoth:
		add("spent", sum.Spent)
		add("in", sum.In)
	case transactions.OnlySpent, transactions.FoundSpent, transactions.OneBudget, transactions.OneEvent:
		add("spent", sum.Spent)
	case transactions.OnlyIn, transactions.OnlyInKnown, transactions.FoundIn:
		add("in", sum.In)
	case transactions.CameBack, transactions.CameBackKnown, transactions.FoundBack, transactions.FoundBackKnown:
		add("back", sum.Back)
	case transactions.OnlyMoved:
		add("moved", sum.Moved)
	case transactions.OneAccount:
		if !sum.Out.Amount.IsZero() {
			add("spent", sum.Out)
		}
		if !sum.In.Amount.IsZero() {
			add("in", sum.In)
		}
	}
	if sum.Case == transactions.Uncounted && sum.Count > 0 && len(sum.Missing) == 0 {
		out = append(out, design.Plural(ctx, "web.transactions.sum.none", sum.Count))
	} else if sum.Uncounted > 0 {
		out = append(out, design.Plural(ctx, "web.transactions.sum.uncounted", sum.Uncounted))
	}
	if len(sum.Missing) > 0 {
		out = append(out, i18n.T(ctx, "web.transactions.strip.without", i18n.Str("currencies", design.Listed(ctx, sum.Missing))))
	}
	return strings.Join(out, i18n.T(ctx, "web.transactions.sep"))
}
