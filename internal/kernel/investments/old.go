// SPDX-License-Identifier: MIT

package investments

import (
	"context"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// OldAPI is what the screen that the new page replaces reads. It goes away with that screen.
type OldAPI interface {
	// OldPage returns everything that screen shows but its charts of single accounts.
	OldPage(ctx context.Context, view View) (OldPage, error)
	// OldCharts returns the development of each list of accounts over the window of a view, whose ids
	// are not looked at. An account that is not an investment account in use is left out.
	OldCharts(ctx context.Context, view View, accountIDs ...[]string) ([]OldChart, error)
}

// OldPage is a Page with what only the old screen shows.
type OldPage struct {
	Page
	// Holdings are those of all accounts shown, the largest first. Those without a value and those in
	// accounts that do not count come last.
	Holdings []OldHolding
	// Invested is what the holdings of accounts that count are worth, and Cash the rest of the
	// balances. Together they are the total, unless an account is Behind.
	Invested, Cash kernel.Total
	// Cost is what the holdings in Opening.Gain cost, and Percent that gain in hundredths of a percent
	// of it, without a sign and nil when they cost nothing.
	Cost    kernel.Total
	Percent *int64
	// ByType divides the investments by the older types of securities. It is nil without a value.
	ByType *Split
}

// OldHolding is a holding with its type, with the price of its security, which is empty for an Unclear
// one, and with its part of everything that counts and has a value, in tenths of a percent. Tenths is nil
// when it has none.
type OldHolding struct {
	Holding
	Quote  Quote
	Type   domain.SecurityType
	Tenths *int64
}

// OldChart is the development of some accounts. Both are empty when it cannot be worked out.
type OldChart struct {
	Points []Point
	Result *Result
}

// NewOld returns the queries of the old screen on k.
func NewOld(k *kernel.Kernel) OldAPI { return service{k} }

func (s service) OldPage(ctx context.Context, view View) (OldPage, error) {
	if err := view.check(); err != nil {
		return OldPage{}, err
	}
	out, err := ask(ctx, s, func(b *books) (OldPage, error) { return b.oldPage(view) })
	out.CanEdit = err == nil && s.canEdit()
	for i := range out.Holdings {
		out.Holdings[i].CanEdit = out.CanEdit
	}
	return out, err
}

func (s service) OldCharts(ctx context.Context, view View, accountIDs ...[]string) ([]OldChart, error) {
	if err := view.check(); err != nil {
		return nil, err
	}
	return ask(ctx, s, func(b *books) ([]OldChart, error) {
		if err := b.readBalances(); err != nil {
			return nil, err
		}
		out := make([]OldChart, len(accountIDs))
		for i, ids := range accountIDs {
			some := slices.DeleteFunc(slices.Clone(b.accounts), func(a domain.Account) bool { return !slices.Contains(ids, a.ID) })
			var page Page
			if err := b.sceneOf(view, some).development(&page); err != nil {
				return nil, err
			}
			out[i] = OldChart{Points: page.Points, Result: page.Result}
		}
		return out, nil
	})
}

func (b *books) oldPage(view View) (OldPage, error) {
	page, err := b.page(view)
	out := OldPage{Page: page}
	if err != nil || page.Empty {
		return out, err
	}
	shown, _, _, err := b.shown(view)
	if err != nil {
		return OldPage{}, err
	}
	s := b.sceneOf(view, counting(shown))
	parts, cash, err := s.slices()
	if err != nil {
		return OldPage{}, err
	}
	out.Cash = cash
	if err := s.oldSums(&out); err != nil {
		return OldPage{}, err
	}
	if err := s.oldHoldings(&out, s.heldIn(shown), parts); err != nil {
		return OldPage{}, err
	}
	if len(parts) == 0 {
		return out, nil
	}
	byType, err := gather(parts, func(p slice) string { return string(p.SecurityType.Normalized()) }, s.base(0))
	if err != nil {
		return OldPage{}, err
	}
	divided, err := divide(append(byType, Part{Kind: Uninvested, Value: cash}), nil)
	out.ByType = &Split{Parts: divided}
	return out, err
}

// oldSums adds up what the holdings are worth, and what those with a known gain cost.
func (s scene) oldSums(out *OldPage) error {
	worth, err := s.summer()
	if err != nil {
		return err
	}
	cost, err := s.summer()
	if err != nil {
		return err
	}
	for _, h := range s.held {
		if h.value != nil {
			if err := worth.Add(*h.value); err != nil {
				return err
			}
		}
		if h.gain != nil {
			if err := cost.Add(money.New(*h.Cost, h.Position.Currency)); err != nil {
				return err
			}
		}
	}
	out.Invested, out.Cost = worth.Total(), cost.Total()
	percent, ok, err := holdings.Share(out.Opening.Gain.Amount.Amount, out.Cost.Amount.Amount, WholePercent)
	if ok {
		out.Percent = &percent
	}
	return err
}

func (s scene) oldHoldings(out *OldPage, list []held, parts []slice) error {
	worth := map[string]*money.Money{}
	var sum int64
	for _, part := range parts {
		if part.missing == "" {
			worth[part.ID] = amountOf(part.worth, s.rates.Base)
			sum += part.worth // the parts of a sum that fits
		}
	}
	slices.SortStableFunc(list, func(x, y held) int { return largest(worth[x.ID], worth[y.ID]) })
	quotes := map[string]Quote{}
	for _, quote := range s.quotes(s.books.held) {
		for _, id := range quote.HoldingIDs {
			quotes[id] = quote
		}
	}
	for _, h := range list {
		described, err := s.describe(h.ID)
		if err != nil {
			return err
		}
		row := OldHolding{Holding: described, Quote: quotes[h.ID], Type: h.SecurityType}
		if part := worth[h.ID]; part != nil {
			tenths, ok, err := holdings.Share(part.Amount, sum, 1000)
			if err != nil {
				return err
			}
			if ok {
				row.Tenths = &tenths
			}
		}
		out.Holdings = append(out.Holdings, row)
	}
	return nil
}
