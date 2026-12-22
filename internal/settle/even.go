// SPDX-License-Identifier: MIT

// Package settle works out who owes whom over shared costs and payments, and the payments that bring
// everyone to even. formal/lean/CashFlux/Settle.lean proves that they do, to the last cent.
package settle

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Paid is money one person laid out, and who bears it: a cost with everyone's part, or a payment
// that the person who got it bears alone. All amounts are in the same currency and none is negative.
type Paid struct {
	By    string
	Parts []Part
	// Payment says that it was a payment from one person to another and not a cost.
	Payment bool
}

// Part is what one person bears.
type Part struct {
	Person string
	Amount int64
}

// Balance is where one person stands. Net is Paid − Part + Gave − Got: above zero when others owe
// them.
type Balance struct {
	Person                string
	Paid, Part, Gave, Got int64
	Net                   int64
}

// Balances adds up what everyone paid and bears, by person. The Net amounts add up to zero. The error
// is a sum too large to work with, or a negative part.
func Balances(all []Paid) ([]Balance, error) {
	people := map[string]*Balance{}
	of := func(person string) *Balance {
		if people[person] == nil {
			people[person] = &Balance{Person: person}
		}
		return people[person]
	}
	for _, paid := range all {
		by := of(paid.By)
		for _, part := range paid.Parts {
			if part.Amount < 0 {
				return nil, fmt.Errorf("settle: a part of %d is below zero", part.Amount)
			}
			bears := of(part.Person)
			laid, borne := &by.Paid, &bears.Part
			if paid.Payment {
				laid, borne = &by.Gave, &bears.Got
			}
			for _, sum := range []*int64{laid, borne} {
				var err error
				if *sum, err = money.Add(*sum, part.Amount); err != nil {
					return nil, fmt.Errorf("settle: add up: %w", err)
				}
			}
		}
	}
	out := make([]Balance, 0, len(people))
	for _, b := range people {
		laid, err := money.Add(b.Paid, b.Gave)
		if err != nil {
			return nil, fmt.Errorf("settle: add up: %w", err)
		}
		borne, err := money.Add(b.Part, b.Got)
		if err != nil {
			return nil, fmt.Errorf("settle: add up: %w", err)
		}
		b.Net = laid - borne // Neither is negative, so the difference fits.
		out = append(out, *b)
	}
	slices.SortFunc(out, func(a, b Balance) int { return cmp.Compare(a.Person, b.Person) })
	return out, nil
}

// Owed is a payment that has to be made. Amount is positive.
type Owed struct {
	From, To string
	Amount   int64
}

// Even returns the payments that bring everyone to zero, the largest first. The person who owes most
// pays the one who is owed most until one of the two is even, and so on; a tie goes to the smaller id.
// There are fewer payments than people with a balance. Proved in formal/lean/CashFlux/Settle.lean.
func Even(balances []Balance) []Owed {
	var owe, owed []Balance
	for _, b := range balances {
		switch {
		case b.Net < 0:
			b.Net = -b.Net // It is above the smallest number: see Balances.
			owe = append(owe, b)
		case b.Net > 0:
			owed = append(owed, b)
		}
	}
	largest := func(a, b Balance) int { return cmp.Or(cmp.Compare(b.Net, a.Net), cmp.Compare(a.Person, b.Person)) }
	slices.SortFunc(owe, largest)
	slices.SortFunc(owed, largest)
	var out []Owed
	for len(owe) > 0 && len(owed) > 0 {
		amount := min(owe[0].Net, owed[0].Net)
		out = append(out, Owed{From: owe[0].Person, To: owed[0].Person, Amount: amount})
		owe[0].Net, owed[0].Net = owe[0].Net-amount, owed[0].Net-amount
		if owe[0].Net == 0 {
			owe = owe[1:]
		}
		if owed[0].Net == 0 {
			owed = owed[1:]
		}
	}
	slices.SortStableFunc(out, func(a, b Owed) int {
		return cmp.Or(cmp.Compare(b.Amount, a.Amount), cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To))
	})
	return out
}
