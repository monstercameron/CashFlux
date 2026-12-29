// SPDX-License-Identifier: MIT

package accounts

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// TypeChoice is a type of account that can be chosen, with what a form asks about it.
type TypeChoice struct {
	Type domain.AccountType
	Kind accountkind.Kind
	// EitherSide means that the type does not say whether the account is owned or owed.
	EitherSide bool
	// Spent is set for money to spend, which does not grow in value. Valued is set for a home or a car, which is worth
	// something but holds no money that earns interest, is locked or is at a bank.
	Spent, Valued bool
	// Limited is set for what can have a credit limit. Lockable is set for accounts that can be
	// locked until a day; saving ignores a lock day on all others.
	Limited, Lockable bool
}

// offered are the types to choose from, in the order of a form. Bills have a page of their own by now, so utilities is
// not here: only an account that already is one keeps it.
var offered = []domain.AccountType{
	domain.TypeChecking, domain.TypeDebit, domain.TypeSavings, domain.TypeCash,
	domain.TypeCreditCard, domain.TypeLineOfCredit,
	domain.TypeLoan, domain.TypePersonalLoan, domain.TypeMortgage,
	domain.TypeInvestment, domain.TypeRetirement, domain.TypeCrypto,
	domain.TypeProperty, domain.TypeVehicle,
	domain.TypeOther,
}

// typeChoices are the types an account can still have. One with transactions stays on its side, because they would read
// the other way round.
func typeChoices(now Draft, fixed bool) []TypeChoice {
	var out []TypeChoice
	for _, t := range offered {
		if t == domain.TypeOther && now.Type == domain.TypeUtilities {
			out = append(out, choiceOf(now.Type))
		}
		if choice := choiceOf(t); !fixed || choice.EitherSide || t.IsLiability() == now.Debt() {
			out = append(out, choice)
		}
	}
	return out
}

func choiceOf(t domain.AccountType) TypeChoice {
	kind := accountkind.OfType(t)
	return TypeChoice{
		Type: t, Kind: kind, EitherSide: t == domain.TypeOther,
		Spent: kind == accountkind.Cash, Valued: kind == accountkind.Property, Limited: kind == accountkind.Cards,
		Lockable: accountedit.IsLockable(t),
	}
}

// Debt reports whether the account is money owed.
func (d Draft) Debt() bool { return d.Class() == domain.ClassLiability }

// TypeOf returns the choice for a type, or none of its marks for one that is not offered.
func (f Form) TypeOf(t domain.AccountType) TypeChoice {
	if i := slices.IndexFunc(f.Types, func(c TypeChoice) bool { return c.Type == t }); i >= 0 {
		return f.Types[i]
	}
	return TypeChoice{Type: t}
}
