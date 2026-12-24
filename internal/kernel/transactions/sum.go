// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"
)

func (s service) Sum(ctx context.Context, view View, transactionIDs []string) (Answer, error) {
	return query(ctx, s, func(b *books) (Answer, error) {
		f, err := b.filterOf(view)
		if err != nil {
			return Answer{}, err
		}
		hits, err := f.find(f.days.has)
		if err != nil {
			return Answer{}, err
		}
		chosen := set(transactionIDs)
		hits = slices.DeleteFunc(hits, func(h hit) bool { return !chosen[h.ID] })
		out := Answer{Case: NothingListed, From: f.days.from, To: f.days.to, Span: f.span(), Count: len(hits)}
		if len(hits) == 0 {
			return out, nil
		}
		if err := f.sum(&out, hits); err != nil {
			return Answer{}, err
		}
		out.Case = pick(out, Uncounted, SpentAndIn, OnlySpent, OnlyIn, CameBack, OnlyMoved)
		f.also(&out, hits)
		return out, nil
	})
}
