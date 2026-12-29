// SPDX-License-Identifier: MIT

package debt

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

// mostExtra is above any amount a household has. It keeps every sum of a plan within range.
const mostExtra = 1e15

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the debt area on k.
func New(k *kernel.Kernel) API { return service{k} }

func ask[T any](ctx context.Context, s service, answer func(b *books) (T, error)) (T, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (T, error) {
		b, err := s.read(r)
		if err != nil {
			var none T
			return none, err
		}
		return answer(b)
	})
}

func (s service) Frame(ctx context.Context) (Frame, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Frame, error) {
		b, err := s.read(r)
		if err != nil {
			return Frame{}, err
		}
		members, err := kernel.List(r, kernel.Members)
		if err != nil {
			return Frame{}, err
		}
		return b.frame(members), nil
	})
}

func (s service) Page(ctx context.Context, view View) (Page, error) {
	now := s.k.Now()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		snap, base, err := cachedPageBase(r, now)
		if err != nil {
			return Page{}, err
		}
		b := booksFromSnapshot(snap, s.k.Allows(kernel.EditRecords))
		b.turn = func() error { return kernel.Turn(r) }
		return b.pageWithBase(view, base)
	})
}

func (s service) Detail(ctx context.Context, accountID string, view View) (Detail, error) {
	return ask(ctx, s, func(b *books) (Detail, error) { return b.detail(accountID, view) })
}

func (s service) Combine(ctx context.Context, offer Offer) (Combined, error) {
	return ask(ctx, s, func(b *books) (Combined, error) { return b.combine(offer) })
}

func (s service) Estimate(ctx context.Context, single Single) (Estimate, error) {
	return ask(ctx, s, func(b *books) (Estimate, error) { return b.estimate(single) })
}

func (s service) SetPlan(ctx context.Context, edit PlanEdit) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "debt.setPlan", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		var problems kernel.Problems
		if extra := edit.Extra; extra.Amount < 0 || extra.Amount > mostExtra || extra.Currency != household.BaseCurrency {
			problems.Add("extra", ProblemExtra)
		}
		if edit.By != "" && edit.By != ByRate && edit.By != ByBalance {
			problems.Add("by", ProblemExtra)
		}
		if err := problems.Err(); err != nil {
			return err
		}
		saved, err := kernelread.ReadDebtPlan(tx)
		if err != nil {
			return err
		}
		next := kernelread.DebtPlan{Extra: edit.Extra.Amount, Strategy: strategy(edit.By, saved.Strategy)}
		if next == saved {
			return nil
		}
		stamp, err := stampOf(tx)
		if err != nil {
			return err
		}
		if stamp != edit.Stamp {
			return kernel.ErrConflict
		}
		return kernelread.SaveDebtPlan(tx, next)
	}})
}

func (s service) SetInPlan(ctx context.Context, accountID string, in bool) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "debt.setInPlan", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		account, err := kernel.Require(tx, kernel.Accounts, accountID)
		if err != nil {
			return err
		}
		var problems kernel.Problems
		switch {
		case !isDebt(account) || account.Archived:
			problems.Add("account", ProblemNotDebt)
		case account.ExcludeFromNetWorth:
			problems.Add("account", ProblemLeftOut)
		}
		if err := problems.Err(); err != nil {
			return err
		}
		if account.IncludeInPayoff != nil && *account.IncludeInPayoff == in {
			return nil
		}
		account.IncludeInPayoff = &in
		return kernel.Put(tx, kernel.Accounts, account)
	}})
}

// strategy is an order as payoff knows it, or other when it is none.
func strategy(by Order, other payoff.Strategy) payoff.Strategy {
	switch by {
	case ByRate:
		return payoff.Avalanche
	case ByBalance:
		return payoff.Snowball
	default:
		return other
	}
}

func orderOf(by payoff.Strategy) Order {
	if by == payoff.Snowball {
		return ByBalance
	}
	return ByRate
}
