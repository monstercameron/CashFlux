// SPDX-License-Identifier: MIT

// Package accountkind says what an account counts as: its kind, whether its money can be spent now,
// and whether it is part of the household's totals. Every page that adds up "cash and savings" or
// lists accounts by kind asks here, so that no two of them show different figures. Whether an amount
// is owned or owed is up to balancesheet.SideOf.
package accountkind

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/liquidity"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Kind is a rough kind of account.
type Kind string

// The kinds. Locked is cash that cannot be used before a day, and Loans includes mortgages.
const (
	Cash     Kind = "cash"
	Locked   Kind = "locked"
	Invested Kind = "invested"
	Property Kind = "property"
	Other    Kind = "other"
	Cards    Kind = "cards"
	Loans    Kind = "loans"
)

// All returns the kinds in the order every page shows them: what people own, then what they owe, and at the end Other,
// which is what is left over.
func All() []Kind { return []Kind{Cash, Locked, Invested, Property, Cards, Loans, Other} }

// OfType returns the kind of a type of account. It is never Locked, which depends on the account and
// the day. A type that is not known is Other.
func OfType(t domain.AccountType) Kind {
	switch t {
	case domain.TypeChecking, domain.TypeDebit, domain.TypeSavings, domain.TypeCash:
		return Cash
	case domain.TypeCreditCard, domain.TypeLineOfCredit:
		return Cards
	case domain.TypeLoan, domain.TypePersonalLoan, domain.TypeMortgage:
		return Loans
	case domain.TypeInvestment, domain.TypeRetirement, domain.TypeCrypto:
		return Invested
	case domain.TypeProperty, domain.TypeVehicle:
		return Property
	default:
		return Other
	}
}

// Of returns the kind an account is on a day.
func Of(a domain.Account, day time.Time) Kind {
	kind := OfType(a.Type)
	if kind == Cash && liquidity.Of(a, day) != liquidity.Available {
		return Locked
	}
	return kind
}

// Counts reports whether an account is part of the household's totals: it is in use, and nobody chose
// to leave it out. An account without an exchange rate counts but cannot be added up; kernel.Total
// names its currency.
func Counts(a domain.Account) bool { return a.CountsInNetWorth() }

// Spendable reports whether an amount in an account is part of "cash and savings", the money that can
// be spent on a day. stated is the amount as a person reads it, so money owed is negative. The
// account counts, is cash, is not locked, and is not overdrawn, for then there is nothing to spend.
func Spendable(a domain.Account, stated int64, day time.Time) bool {
	return Counts(a) && Of(a, day) == Cash && stated >= 0
}

// Overdrawn returns by how much an account is below zero. stated is the amount as a person reads it. Any account of the
// household's can be, except a debt, which owes, and a house or a car, which only has a value.
func Overdrawn(a domain.Account, stated money.Money) (by money.Money, below bool) {
	if a.IsLiability() || OfType(a.Type) == Property || !stated.IsNegative() {
		return money.Money{}, false
	}
	by, err := stated.NegChecked()
	return by, err == nil
}

// OverLimit returns by how much a card is over its limit on a day. stated is the amount as a person reads it, so what
// is owed is negative. A limit in another currency than the account says nothing.
func OverLimit(a domain.Account, stated money.Money, day time.Time) (by money.Money, over bool) {
	if Of(a, day) != Cards || !a.CreditLimit.IsPositive() || !stated.IsNegative() {
		return money.Money{}, false
	}
	by, err := money.Zero(stated.Currency).Sub(stated)
	if err == nil {
		by, err = by.Sub(a.CreditLimit)
	}
	return by, err == nil && by.IsPositive()
}

// Confirmable reports whether somebody can look up an account's balance and confirm it. A utilities
// account cannot be: it stands for a bill, and has no balance at a bank.
func Confirmable(a domain.Account) bool { return a.Type != domain.TypeUtilities }
