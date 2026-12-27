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
	need, err := int64(0), error(nil)
	if preNeed != nil {
		need = *preNeed
	} else if need, err = b.goalNeed(memberID); err != nil {
		return err
	}
	if p.Amount == nil {
		if need > 0 {
			p.Concern = &Concern{Kind: ConcernGoals, Amount: money.New(need, b.Rates.Base)}
		}
		return nil
	}
	spare, err := b.within(b.left, code)
	if err != nil {
		return err
	}
	// Each of these says how much is wrong with a split; nothing up to zero.
	short := func(amount int64, _ []int64) (int64, error) { return money.Sub(amount, p.Source.Free.Amount) }
	spoken := func(_ int64, gets []int64) (int64, error) {
		takes, _, err := b.takes(d, gets, code)
		if err != nil {
			return 0, err
		}
		return money.Sub(takes, spare)
	}
	kept := func(_ int64, gets []int64) (int64, error) {
		stays, leaves, err := b.stays(d, gets, code)
		if err != nil || !leaves || !b.Keep.IsPositive() || !b.isCash(p.Source.AccountID) {
			return 0, err
		}
		return money.Sub(b.Keep.Amount, stays)
	}

	about := []func(int64, []int64) (int64, error){short, spoken}
	if need <= 0 {
		about = append(about, kept)
	}
	for i, wrong := range about {
		much, err := wrong(p.Amount.Amount, d.gets)
		if err != nil {
			return err
		}
		if much <= 0 {
			continue
		}
		switch i {
		case 0:
			p.Concern = &Concern{Kind: ConcernShort, Amount: money.New(much, code)}
		case 1:
			_, saved, err := b.takes(d, d.gets, code)
			if err != nil {
				return err
			}
			p.Concern = &Concern{Kind: ConcernSpoken, Amount: money.New(much, code), Until: safespend.Until(b.Today)}
			if part := min(saved, much); part > 0 {
				savings := money.New(part, code)
				p.Concern.Savings = &savings
			}
		default:
			stays, _, err := b.stays(d, d.gets, code)
			if err != nil {
				return err
			}
			p.Concern = &Concern{Kind: ConcernKeep, Amount: money.New(max(stays, 0), b.Rates.Base)}
		}
		return b.suggest(d, code, about, wrong)
	}
	if need > 0 {
		p.Concern = &Concern{Kind: ConcernGoals, Amount: money.New(need, b.Rates.Base)}
	}
	return nil
}

// suggest puts the largest amount that raises none of the concerns into the one there is, so that one step
// is enough. When there is none it is the largest without that one concern.
func (b *book) suggest(d *draft, code string, all []func(int64, []int64) (int64, error), one func(int64, []int64) (int64, error)) error {
	for _, wrong := range [][]func(int64, []int64) (int64, error){all, {one}} {
		use, anew, err := b.most(d, func(amount int64, gets []int64) (bool, error) {
			for _, much := range wrong {
				if n, err := much(amount, gets); err != nil || n > 0 {
					return false, err
				}
			}
			return true, nil
		})
		if err != nil {
			return err
		}
		if use > 0 {
			amount := money.New(use, code)
			d.plan.Concern.Use, d.plan.Concern.Anew = &amount, anew
			return nil
		}
	}
	return nil
}

// takes is what the places get of the money that Home says is left, and how much of it only moves to the
// household's own savings. What goals get in the split of the part they still need this month is no such
// money, because Home has taken it off for them already, and neither is what no place takes, because that
// stays where it is.
func (b *book) takes(d *draft, gets []int64, code string) (all, saved int64, err error) {
	for i, c := range d.places {
		needs, err := b.needs(c, code)
		if err != nil {
			return 0, 0, err
		}
		part := max(gets[i]-needs, 0)
		if all, err = money.Add(all, part); err != nil {
			return 0, 0, err
		}
		if c.Does == Transfer && b.isCash(c.RecordID) {
			saved += part // It is a part of all.
		}
	}
	return all, saved, nil
}

// stays is what the household has after bills and goals when a split leaves its cash, and whether anything
// does. What is set aside for a goal does not count as kept, because no cent counts for both
// (CashFlux.SafeSpend).
func (b *book) stays(d *draft, gets []int64, code string) (after int64, leaves bool, err error) {
	var goes int64
	for i, c := range d.places {
		if c.Does == SetAside || c.Does == Transfer && !b.isCash(c.RecordID) {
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

// most returns the largest amount below the one of the plan that fits. It keeps what a person chose for some
// places when an amount fits with that; anew says that it is split by the rules alone. When an amount fits,
// every smaller one has to fit too, down to what was chosen.
func (b *book) most(d *draft, fits func(amount int64, gets []int64) (bool, error)) (most int64, anew bool, err error) {
	try := func(amount int64, fixed map[string]int64) (bool, error) {
		gets, _, over, err := divide(amount, d.places, fixed, b.stored.rules.Split)
		if err != nil || over > 0 {
			return false, err
		}
		return fits(amount, gets)
	}
	search := func(low int64, fixed map[string]int64) (int64, error) {
		high := d.plan.Amount.Amount
		for low+1 < high {
			middle := low + (high-low)/2
			if ok, err := try(middle, fixed); err != nil {
				return 0, err
			} else if ok {
				low = middle
			} else {
				high = middle
			}
		}
		return low, nil
	}
	var chosen int64
	for _, amount := range d.fixed {
		if chosen, err = money.Add(chosen, amount); err != nil {
			return 0, false, err
		}
	}
	if len(d.fixed) > 0 && chosen < d.plan.Amount.Amount {
		ok, err := try(chosen, d.fixed)
		if ok && err == nil {
			most, err = search(chosen, d.fixed)
		}
		if err != nil || most > 0 {
			return most, false, err
		}
	}
	most, err = search(0, nil)
	return most, len(d.fixed) > 0, err
}
