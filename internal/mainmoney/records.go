// SPDX-License-Identifier: MIT

package mainmoney

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The amounts in records.
const (
	PlanStart Kind = "planStart" // what a plan begins with
	PlanItem  Kind = "planItem"  // what comes in or goes out in it
	Essential Kind = "essential" // the month from which the target of an emergency fund was worked out
)

// Plan returns a plan with its amounts changed from the main currency base into another one, and those
// that are set, as they were. Without a change it only finds them. What a household plan begins with is
// worked out each time.
func Plan(p domain.Plan, base string, change func(money.Money) (money.Money, error)) (domain.Plan, []Amount, error) {
	var found []Amount
	var err error
	if !p.Household {
		if p.StartBalance, err = moved(p.StartBalance, Amount{Kind: PlanStart, Name: p.Name}, base, change, &found); err != nil {
			return p, nil, err
		}
	}
	p.Items = slices.Clone(p.Items)
	for i := range p.Items {
		item := &p.Items[i]
		if item.Amount, err = moved(item.Amount, Amount{Kind: PlanItem, Name: p.Name, Part: item.Label}, base, change, &found); err != nil {
			return p, nil, err
		}
	}
	return p, found, nil
}

// Goal does the same for a goal. What it has and what it is to reach name their currency.
func Goal(g domain.Goal, base string, change func(money.Money) (money.Money, error)) (domain.Goal, []Amount, error) {
	var found []Amount
	var err error
	g.EssentialBasisMinor, err = moved(g.EssentialBasisMinor, Amount{Kind: Essential, Name: g.Name}, base, change, &found)
	return g, found, err
}

func moved(minor int64, what Amount, base string, change func(money.Money) (money.Money, error), found *[]Amount) (int64, error) {
	if minor == 0 {
		return 0, nil
	}
	what.Money = money.New(minor, base)
	*found = append(*found, what)
	if change == nil {
		return minor, nil
	}
	after, err := change(what.Money)
	return after.Amount, err
}
