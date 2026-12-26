// SPDX-License-Identifier: MIT

package allocation

import (
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/safespend"
)

// goalNeed returns what the visible goals still ask for this month in the household's currency.
func (b *book) goalNeed(memberID string) (int64, error) {
	var needs []money.Money
	for _, g := range b.Goals {
		if sees(memberID, g.OwnerID) {
			needs = append(needs, g.Needs)
		}
	}
	return b.sum(needs)
}

// concern finds the one thing to know before sharing out.
func (b *book) concern(d *draft, memberID, code string, preNeed *int64) error {
	p := &d.plan
	use := func(amount int64) *money.Money {
		if amount <= 0 {
			return nil
		}
		out := money.New(amount, code)
		return &out
	}
	if p.Amount != nil && p.Amount.Amount > p.Source.Free.Amount {
		p.Concern = &Concern{Kind: ConcernShort, Amount: money.New(p.Amount.Amount-p.Source.Free.Amount, code), Use: use(p.Source.Free.Amount)}
		return nil
	}
	var need int64
	var err error
	if preNeed != nil {
		need = *preNeed
	} else if need, err = b.goalNeed(memberID); err != nil {
		return err
	}
	if p.Amount != nil {
		if spoken, err := b.spoken(d, code, use); err != nil || spoken {
			return err
		}
	}
	if need > 0 {
		p.Concern = &Concern{Kind: ConcernGoals, Amount: money.New(need, b.Rates.Base)}
		return nil
	}
	if p.Amount == nil {
		return nil
	}
	return b.keeps(d, code, use)
}

// spoken warns when the amount takes money that bills or goals need. What goals get in the split of the
// part they still need this month is no such money, because Home has taken it off for them already, and
// neither is what no place takes, because that stays where it is.
func (b *book) spoken(d *draft, code string, use func(int64) *money.Money) (bool, error) {
	spare, err := b.within(b.left, code)
	if err != nil {
		return false, err
	}
	over := func(gets []int64) (int64, error) {
		var takes int64
		for i, c := range d.places {
			needs, err := b.needs(c, code)
			if err == nil {
				takes, err = money.Add(takes, max(gets[i]-needs, 0))
			}
			if err != nil {
				return 0, err
			}
		}
		return money.Sub(takes, spare)
	}
	much, err := over(d.gets)
	if err != nil || much <= 0 {
		return false, err
	}
	most, err := b.most(d, func(_ int64, gets []int64) (bool, error) {
		much, err := over(gets)
		return much <= 0, err
	})
	d.plan.Concern = &Concern{Kind: ConcernSpoken, Amount: money.New(much, code), Until: safespend.Until(b.Today), Use: use(most)}
	return true, err
}

// needs is what the goals of a place still ask for this month, those that pay off a debt at its place.
func (b *book) needs(c candidate, code string) (int64, error) {
	of := c.Goals
	if c.Kind == Goal {
		of = []Choice{{ID: c.RecordID}}
	}
	var sum int64
	for _, goal := range of {
		g, ok := b.Goal(goal.ID)
		if !ok || g.Needs.IsZero() {
			continue
		}
		needs, err := b.Rates.Convert(g.Needs, code)
		if err == nil {
			sum, err = money.Add(sum, needs.Amount)
		}
		if err != nil {
			return 0, err
		}
	}
	return sum, nil
}

// most returns the largest amount below the one of the plan that fits when it is split by the rules. When
// an amount fits, every smaller one has to fit too.
func (b *book) most(d *draft, fits func(amount int64, gets []int64) (bool, error)) (int64, error) {
	low, high := int64(0), d.plan.Amount.Amount
	for low+1 < high {
		middle := low + (high-low)/2
		gets, _, _, err := divide(middle, d.places, nil, b.stored.rules.Split)
		if err != nil {
			return 0, err
		}
		if ok, err := fits(middle, gets); err != nil {
			return 0, err
		} else if ok {
			low = middle
		} else {
			high = middle
		}
	}
	return low, nil
}

// keeps warns when less would stay after bills and goals than the household wants to keep. What is set
// aside for a goal does not count as kept, because no cent counts for both (CashFlux.SafeSpend).
func (b *book) keeps(d *draft, code string, use func(int64) *money.Money) error {
	if !b.Keep.IsPositive() || !b.isCash(d.plan.Source.AccountID) {
		return nil
	}
	left := func(gets []int64) (after int64, leaves bool, err error) {
		var goes int64
		for i, c := range d.places {
			if c.Does == SetAside || c.Does == Transfer && !b.isCash(c.RecordID) {
				var err error
				if goes, err = money.Add(goes, gets[i]); err != nil {
					return 0, false, err
				}
			}
		}
		base, err := b.Rates.Convert(money.New(goes, code), b.Rates.Base)
		if err != nil {
			return 0, false, err
		}
		after, err = money.Sub(b.left, base.Amount)
		return after, goes > 0, err
	}
	after, leaves, err := left(d.gets)
	if err != nil || !leaves || after >= b.Keep.Amount {
		return err
	}
	most, err := b.most(d, func(_ int64, gets []int64) (bool, error) {
		there, _, err := left(gets)
		return there >= b.Keep.Amount, err
	})
	d.plan.Concern = &Concern{Kind: ConcernKeep, Amount: money.New(max(after, 0), b.Rates.Base), Use: use(most)}
	return err
}
