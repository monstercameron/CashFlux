// SPDX-License-Identifier: MIT

package allocation

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// OldAPI is what the screen that the new page replaces does. It goes away with that screen.
type OldAPI interface {
	// Look is API.Plan with the weights, the split and the limit that are on the screen in place of
	// the household's rules. It saves nothing.
	Look(ctx context.Context, ask OldAsk) (Old, error)
	// Carry is API.Share for what Look showed.
	Carry(ctx context.Context, id string, ask OldAsk, seen kernel.Stamp) (kernel.Receipt, error)
}

// NewOld returns what the old screen does on k.
func NewOld(k *kernel.Kernel) OldAPI { return service{k} }

// OldAsk is what stands in the fields of the old screen. Its amounts are in the household's main
// currency, so only accounts in that currency are its sources.
type OldAsk struct {
	MemberID string
	// Amount, Reserve and Most are as typed. Reserve is taken off Amount.
	Amount, Reserve, Most string
	Weights               domain.AllocationProfile
	Fill                  bool
}

// Old is what the old screen shows.
type Old struct {
	// Plan has no Places when no weight counts.
	Plan
	// Unreadable says that a field is no amount, and nothing is split then.
	Unreadable bool
	// Amount, Reserve, Most and Shared are in minor units of the main currency. Shared is Amount less
	// Reserve, and Kept is what no place gets of Amount.
	Amount, Reserve, Most, Shared, Kept int64
	// Goals and Transfers count the places that get something, and ToGoals and ToMove add it up.
	// What stays where it is counts in neither.
	Goals, Transfers int
	ToGoals, ToMove  money.Money
	// Refused says why Carry would refuse; nil when it would not.
	Refused error
	// Yearly has the lines of Plan.Compare, and debts without interest after them.
	Yearly []OldYearly
	// Apart is the difference between the first two lines of Yearly, nil without two amounts. Near
	// says that it is so small that either is fine.
	Apart *money.Money
	Near  bool
}

// OldYearly is one line of the comparison.
type OldYearly struct {
	Yearly
	// Takes is what the place can take when that is less than Shared.
	Takes *money.Money
}

func (s service) Look(ctx context.Context, ask OldAsk) (Old, error) {
	return query(ctx, s, func(b *book, now time.Time) (Old, error) {
		out, _, err := b.old(now, ask)
		out.CanEdit = s.k.Allows(kernel.EditRecords)
		out.CanShare = out.CanEdit && out.Refused == nil
		return out, err
	})
}

func (s service) Carry(ctx context.Context, id string, ask OldAsk, seen kernel.Stamp) (kernel.Receipt, error) {
	return s.share(ctx, id, seen, func(b *book, now time.Time) (*draft, error) {
		out, d, err := b.old(now, ask)
		return d, errors.Join(err, out.Refused)
	})
}

// old makes the plan of the old screen.
func (b *book) old(now time.Time, ask OldAsk) (Old, *draft, error) {
	base := b.Rates.Base
	var out Old
	for _, field := range []struct {
		typed string
		to    *int64
	}{{ask.Amount, &out.Amount}, {ask.Reserve, &out.Reserve}, {ask.Most, &out.Most}} {
		if strings.TrimSpace(field.typed) == "" {
			continue
		}
		minor, err := money.ParseMinor(field.typed, b.Rates.TwoDecimals.Decimals(base))
		if err != nil || minor < 0 {
			out.Unreadable = true
			continue
		}
		*field.to = minor
	}
	rules := &b.stored.rules
	rules.Mix, rules.Weights, rules.Split, rules.Most = "", weightsOf(ask.Weights), Each, nil
	if ask.Fill {
		rules.Split = Order
	}
	if out.Most > 0 {
		most := money.New(out.Most, base)
		rules.Most = &most
	}
	weighed := rules.Weights.usable()
	if !weighed {
		rules.Weights, _ = builtIn(MixBalanced)
	}
	sources, err := b.sources(ask.MemberID)
	if err != nil {
		return out, nil, err
	}
	at := slices.IndexFunc(sources, func(s Source) bool { return s.Free.Currency == base })
	in := Ask{MemberID: ask.MemberID}
	if at >= 0 {
		in.FromAccountID = sources[at].AccountID
	}
	out.Shared = max(out.Amount-out.Reserve, 0)
	shared := money.New(out.Shared, base)
	if weighed && at >= 0 && !out.Unreadable {
		in.Amount = &shared
	}
	d, err := b.draft(now, in)
	if err != nil {
		return out, nil, err
	}
	if out.Plan = d.plan; !weighed {
		out.Places = nil
	}
	if at < 0 {
		out.Available = money.Zero(base)
	}
	out.Refused = d.refusal()
	if in.Amount == nil && out.Amount > 0 {
		var problems kernel.Problems
		switch {
		case out.Unreadable:
			problems.Add("amount", ProblemAmount)
		case !weighed:
			problems.Add("weights", ProblemWeights)
		default:
			problems.Add("from", ProblemFrom)
		}
		out.Refused = problems.Err()
	}
	return out, d, out.figures(d, base, b.Rates.TwoDecimals)
}

// figures adds up what the old screen says about the split.
func (o *Old) figures(d *draft, base string, in currency.Units) error {
	o.Kept, o.ToGoals, o.ToMove = o.Amount, money.Zero(base), money.Zero(base)
	takes := map[string]*money.Money{}
	for i, c := range d.places {
		var err error
		if o.Kept, err = money.Sub(o.Kept, d.gets[i]); err != nil {
			return err
		}
		if c.most < o.Shared {
			most := money.New(c.most, base)
			takes[c.ID] = &most
		}
		switch {
		case d.gets[i] == 0:
		case c.Does == SetAside:
			o.Goals++
			if o.ToGoals.Amount, err = money.Add(o.ToGoals.Amount, d.gets[i]); err != nil {
				return err
			}
		case c.Does == Transfer:
			o.Transfers++
			if o.ToMove.Amount, err = money.Add(o.ToMove.Amount, d.gets[i]); err != nil {
				return err
			}
		}
	}
	for _, line := range o.Compare {
		o.Yearly = append(o.Yearly, OldYearly{Yearly: line, Takes: takes[line.PlaceID]})
	}
	if len(o.Yearly) > 1 && o.Yearly[0].Amount != nil && o.Yearly[1].Amount != nil {
		apart, err := o.Yearly[0].Amount.Sub(*o.Yearly[1].Amount)
		if err != nil {
			return err
		}
		o.Apart, o.Near = &apart, apart.Amount <= closeUnits*in.Whole(base)
	}
	if o.Amount > 0 {
		for _, l := range o.LeftOut {
			if l.Why == NoInterest || l.Why == InterestFree {
				o.Yearly = append(o.Yearly, OldYearly{Yearly: Yearly{PlaceID: l.ID, Name: l.Name}})
			}
		}
	}
	return nil
}
