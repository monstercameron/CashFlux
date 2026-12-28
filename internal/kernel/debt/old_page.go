// SPDX-License-Identifier: MIT

package debt

import (
	"cmp"
	"context"
	"slices"

	"github.com/monstercameron/CashFlux/internal/carduse"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
	"github.com/monstercameron/CashFlux/internal/repay"
)

func (s service) OldPage(ctx context.Context) (OldPage, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (OldPage, error) {
		b, err := s.readUncached(r)
		if err != nil {
			return OldPage{}, err
		}
		return b.oldPage()
	})
}

func (b *books) oldPage() (OldPage, error) {
	out := OldPage{Today: b.Today, Count: len(b.planned),
		Edit: PlanEdit{Extra: b.amount(b.saved.Extra), By: orderOf(b.saved.Strategy), Stamp: b.stamp}}
	planned, outside := b.ordered(b.saved.Strategy), b.outside()
	var err error
	if out.Debts, err = b.oldDebts(planned, outside); err != nil {
		return OldPage{}, err
	}
	for _, sum := range []struct {
		of []kernelread.PlannedDebt
		to *kernel.Total
	}{{b.all, &out.Owed}, {planned, &out.Planned}, {outside, &out.Outside}} {
		if *sum.to, err = b.total(sum.of); err != nil {
			return OldPage{}, err
		}
	}
	out.Assets.Amount = b.amount(0)
	for _, account := range b.InUse {
		stated, known := b.Stated(account)
		switch {
		case account.ExcludeFromNetWorth:
		case !known:
			out.Unknown = append(out.Unknown, account.Name)
		case stated > 0:
			if err := b.AddTo(&out.Assets, money.New(stated, account.Currency)); err != nil {
				return OldPage{}, err
			}
		}
	}
	if out.Assets.Amount.IsPositive() && out.Owed.Complete() && out.Assets.Complete() {
		if out.Share, err = money.MulDiv(out.Owed.Amount.Amount, 100, out.Assets.Amount.Amount, money.RoundHalfAwayFromZero); err != nil {
			return OldPage{}, err
		}
	}
	out.Minimums.Amount = b.amount(0)
	for _, d := range b.all {
		if d.Outside != kernelread.LeftOut {
			if err := b.AddTo(&out.Minimums, money.New(max(0, d.Terms.Payment), d.Account.Currency)); err != nil {
				return OldPage{}, err
			}
		}
	}
	if len(b.planned) == 0 {
		return out, nil
	}
	return out, b.oldPlan(&out)
}

func (b *books) oldDebts(planned, outside []kernelread.PlannedDebt) ([]OldDebt, error) {
	var out []OldDebt
	add := func(d kernelread.PlannedDebt, rank int) error {
		code := d.Account.Currency
		row := OldDebt{Account: d.Account, Rank: rank, Reason: Reason(d.Outside), Minimum: money.New(max(0, d.Terms.Payment), code), Interest: money.Zero(code)}
		if d.Known {
			owed := money.New(d.Terms.Owed, code)
			row.Owed = &owed
		}
		var err error
		if d.Terms.HasRate {
			if row.Interest.Amount, err = repay.Interest(d.Terms.Owed, d.Terms.APR, 1); err != nil {
				return err
			}
		}
		missing, err := b.Unbooked(d.Account)
		if err != nil {
			return err
		}
		row.Unbooked = money.New(missing, code)
		row.Used, row.Free, err = b.limit(d)
		out = append(out, row)
		return err
	}
	for i, d := range planned {
		if err := add(d, i+1); err != nil {
			return nil, err
		}
	}
	for _, d := range outside {
		if err := add(d, 0); err != nil {
			return nil, err
		}
	}
	for _, account := range b.InUse {
		if !isDebt(account) || slices.ContainsFunc(b.all, func(d kernelread.PlannedDebt) bool { return d.Account.ID == account.ID }) {
			continue
		}
		terms, err := b.Terms(account)
		if err != nil {
			return nil, err
		}
		if err := add(kernelread.PlannedDebt{Account: account, Known: true, Terms: terms}, 0); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// limit is how much of the limit of a card is used, and what is left of it.
func (b *books) limit(d kernelread.PlannedDebt) (int, *money.Money, error) {
	if !isCard(d.Account) || !d.Known || !d.Account.CreditLimit.IsPositive() {
		return 0, nil, nil
	}
	limit, err := b.Rates.Convert(d.Account.CreditLimit, d.Account.Currency)
	if currency.NoRate(err) {
		return 0, nil, nil
	}
	if err != nil {
		return 0, nil, err
	}
	used, _, err := carduse.Percent(d.Terms.Owed, limit.Amount)
	free := money.New(max(0, limit.Amount-d.Terms.Owed), limit.Currency)
	return used, &free, err
}

// oldPlan fills in what depends on there being a plan.
func (b *books) oldPlan(out *OldPage) error {
	out.Suggested = b.amount(payoff.SuggestedExtra(b.debts()))
	saved, err := b.show(b.saved.Extra, b.saved.Strategy)
	if err != nil {
		return err
	}
	if b.alone, err = b.byThemselves(); err != nil {
		return err
	}
	out.Alone = payments(b.alone.plan.Debts)
	if out.Plan, err = b.plan(saved); err != nil {
		return err
	}
	if out.Trend, err = b.trend(saved); err != nil {
		return err
	}
	for _, order := range []struct {
		by payoff.Strategy
		to *OldOrder
	}{{payoff.Avalanche, &out.Rate}, {payoff.Snowball, &out.Balance}} {
		if *order.to, err = b.oldOrder(order.by); err != nil {
			return err
		}
	}
	out.Better, err = b.better(out.Rate, out.Balance)
	return err
}

func (b *books) oldOrder(by payoff.Strategy) (OldOrder, error) {
	end, err := run(b.sameMoney(b.saved.Strategy), b.clocks(), b.saved.Extra, by)
	if err != nil {
		return OldOrder{}, err
	}
	out := OldOrder{OrderResult: OrderResult{By: orderOf(by), Ends: end.ends, Done: end.Last, Interest: b.amount(end.Interest), Chosen: by == b.saved.Strategy}}
	if !end.ends {
		return out, nil
	}
	out.Months = payments(end.plan.Debts)
	if out.Left, err = b.ahead(end); err != nil {
		return OldOrder{}, err
	}
	when := clocks(b.planned)
	for i, d := range end.plan.Debts {
		out.Cleared = append(out.Cleared, OldCleared{Name: d.Name, Day: when[i].at(d.Month)})
	}
	slices.SortStableFunc(out.Cleared, func(x, y OldCleared) int { return cmp.Or(x.Day.Compare(y.Day), cmp.Compare(x.Name, y.Name)) })
	return out, nil
}

// payments is how many payments the debt takes that takes most.
func payments(debts []payoff.DebtOutcome) int {
	most := 0
	for _, d := range debts {
		most = max(most, d.Month)
	}
	return most
}

func (b *books) better(rate, balance OldOrder) (OldBetter, error) {
	out := OldBetter{Saves: b.amount(0)}
	if !rate.Ends || !balance.Ends {
		return out, nil
	}
	months := repay.Months(rate.Done, balance.Done)
	out.By = Span(repay.SpanOf(months))
	out.Sooner = winner(months)
	saves, err := money.Sub(balance.Interest.Amount, rate.Interest.Amount)
	if err != nil {
		return OldBetter{}, err
	}
	out.Cheaper = winner(cmp.Compare(saves, 0))
	abs, err := money.Abs(saves)
	if err != nil {
		return OldBetter{}, err
	}
	out.Saves.Amount = abs
	return out, nil
}

// winner is the order that wins when the smallest debt first needs that much more.
func winner(more int) Order {
	switch {
	case more > 0:
		return ByRate
	case more < 0:
		return ByBalance
	default:
		return ""
	}
}
