// SPDX-License-Identifier: MIT

package health

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/healthscore"
)

// try fills in what one change would do to the score.
func (h *household) try(page *Page) {
	trials := healthscore.Trials(h.now, true)
	for _, factor := range page.Factors {
		key := parts[slices.IndexFunc(parts, func(p part) bool { return p.kind == factor.Kind })].key
		at := slices.IndexFunc(trials, func(t healthscore.Trial) bool { return t.Key == key })
		if at < 0 {
			continue
		}
		out := Trial{Kind: factor.Kind, Good: trials[at].Good}
		for i, stop := range trials[at].Stops {
			next := stopOf(stop, factor.Kind, page.Factors)
			if i > 0 && factor.Kind != BudgetsFactor {
				next.Amount = &stop.Amount
			}
			out.Stops = append(out.Stops, next)
		}
		page.Trials = append(page.Trials, out)
	}
}

func stopOf(stop healthscore.Stop, kind FactorKind, order []Factor) Stop {
	shares, deducted := healthscore.Points(stop.Result)
	out := Stop{Points: stop.Result.Score, Deducted: deducted, Band: bandOf[stop.Result.Band], Value: int64(stop.Value)}
	switch kind {
	case WorthFactor:
		out.Value *= 10 // From tenths of a percent.
	case KeptFactor, PaymentsFactor, CardsFactor:
		out.Value *= 100
	}
	for _, factor := range order {
		key := parts[slices.IndexFunc(parts, func(p part) bool { return p.kind == factor.Kind })].key
		share := shares[slices.IndexFunc(shares, func(s healthscore.Share) bool { return s.Key == key })]
		out.Parts = append(out.Parts, Part{Kind: factor.Kind, Points: share.Points, Of: share.Of})
	}
	return out
}
