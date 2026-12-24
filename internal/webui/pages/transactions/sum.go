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
	asked := func(t *rx.Track) summed { return summed{p.look(t), strings.Join(chosen.IDs(t), "\n")} }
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
		got, ok := data.Get(t)
		if !ok || got.summed != asked(t) {
			return ""
		}
		return sumText(ctx, got.Answer)
	}
}

// sumText is a sum in a few words, such as "$395.63 spent, $1,088.00 came in".
func sumText(ctx context.Context, sum transactions.Answer) string {
	var out []string
	add := func(key string, total kernel.Total) {
		if !total.Amount.IsZero() {
			out = append(out, i18n.T(ctx, "web.transactions.sum."+key, i18n.Str("amount", design.FullAmount(total.Amount))))
		}
	}
	add("spent", sum.Spent)
	add("back", sum.Back)
	add("in", sum.In)
	if len(out) == 0 {
		add("moved", sum.Moved)
	}
	if len(sum.Missing) > 0 {
		out = append(out, i18n.T(ctx, "web.transactions.strip.without", i18n.Str("currencies", strings.Join(sum.Missing, ", "))))
	}
	return strings.Join(out, ", ")
}
