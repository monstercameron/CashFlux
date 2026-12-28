// SPDX-License-Identifier: MIT

package allocation

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

func (s service) do(ctx context.Context, name string, plan func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: plan})
}

// Share writes nothing that Plan did not show: it makes the same plan again, from what is stored now,
// and stops when that came out differently. formal/allocation/Share.tla has the order of the checks.
func (s service) Share(ctx context.Context, share Share) (kernel.Receipt, error) {
	return s.share(ctx, share.ID, share.Stamp, func(b *book, now time.Time) (*draft, error) {
		var problems kernel.Problems
		if share.Ask.Amount == nil || !share.Ask.Amount.IsPositive() || share.Ask.Amount.ExceedsMax() {
			problems.Add("amount", ProblemAmount)
			return nil, problems.Err()
		}
		for _, fixed := range share.Ask.Fixed {
			if fixed.ExceedsMax() {
				problems.Add("fixed", ProblemFixed)
				return nil, problems.Err()
			}
		}
		d, err := b.draft(now, share.Ask)
		if err != nil {
			return nil, err
		}
		if from := d.plan.Source; from == nil || share.Ask.FromAccountID != "" && share.Ask.FromAccountID != from.AccountID {
			problems.Add("from", ProblemFrom)
		}
		return d, problems.Err()
	})
}

func (s service) share(ctx context.Context, id string, seen kernel.Stamp, again func(*book, time.Time) (*draft, error)) (kernel.Receipt, error) {
	return s.do(ctx, "allocation.share", func(tx *kernel.Tx) error {
		if id == "" {
			var problems kernel.Problems
			problems.Add("id", ProblemAmount)
			return problems.Err()
		}
		if _, done, err := kernel.Value(tx, kernel.Values, sharedKey+id); err != nil || done {
			return err
		}
		b, err := read(tx, tx.Now())
		if err != nil {
			return err
		}
		d, err := again(b, tx.Now())
		if err != nil {
			return err
		}
		if seen != d.plan.Stamp {
			return kernel.ErrConflict
		}
		if err := d.refusal(); err != nil {
			return err
		}
		return carryOut(tx, b, d, id)
	})
}

// carryOut sets money aside for goals and writes down the transfers.
func carryOut(tx *kernel.Tx, b *book, d *draft, id string) error {
	from, err := kernel.Require(tx, kernel.Accounts, d.plan.Source.AccountID)
	if err != nil {
		return err
	}
	for i, c := range d.places {
		if d.gets[i] <= 0 || c.Does == Stay {
			continue
		}
		amount := money.New(d.gets[i], from.Currency)
		if c.Does == SetAside {
			err = setAside(tx, b, c.RecordID, from, amount, id)
		} else {
			err = plan(tx, b, c, from, amount, id)
		}
		if err != nil {
			return err
		}
	}
	return kernel.SetValue(tx, kernel.Values, sharedKey+id, tx.Today().Format("2006-01-02"))
}

func setAside(tx *kernel.Tx, b *book, goalID string, from domain.Account, amount money.Money, id string) error {
	goal, err := goalbook.Require(tx, goalID, tx.Today())
	if err != nil {
		return err
	}
	if goal, err = goals.Earmark(goal, from, amount, b.Rates); err != nil {
		return err
	}
	if goal, err = goal.RecordContributionChecked(domain.GoalContribution{ID: id + "/" + goalID, AccountID: from.ID, At: b.Today, Amount: amount}); err != nil {
		return err
	}
	goal.LastReviewedAt = tx.Now()
	return goalbook.Put(tx, goal)
}

// plan writes a transfer down that somebody has to make.
func plan(tx *kernel.Tx, b *book, c candidate, from domain.Account, amount money.Money, id string) error {
	to, err := kernel.Require(tx, kernel.Accounts, c.RecordID)
	if err != nil {
		return err
	}
	kind := domain.EarmarkKindAccount
	if c.Kind == Debt {
		kind = domain.EarmarkKindDebt
	}
	return kernel.Create(tx, kernel.Earmarks, domain.Earmark{ID: id + "/" + c.RecordID, FromID: from.ID, DestinationID: c.RecordID, DestinationKind: kind,
		Amount: amount, Currency: amount.Currency, Arrives: c.Arrives, CreatedAt: tx.Now(), KnownTxnIDs: waiting.Known(to, b.Accounts, b.Transactions, b.Rates, b.Today)})
}

func (s service) Transferred(ctx context.Context, id string, stamp kernel.Stamp) (kernel.Receipt, error) {
	return s.take(ctx, "allocation.transferred", id, stamp)
}

func (s service) Forget(ctx context.Context, id string, stamp kernel.Stamp) (kernel.Receipt, error) {
	return s.take(ctx, "allocation.forget", id, stamp)
}

func (s service) take(ctx context.Context, name, id string, stamp kernel.Stamp) (kernel.Receipt, error) {
	return s.do(ctx, name, func(tx *kernel.Tx) error {
		if _, err := kernel.RequireStamp(tx, kernel.Earmarks, id, stamp); err != nil {
			return err
		}
		_, err := kernel.Delete(tx, kernel.Earmarks, id)
		return err
	})
}
