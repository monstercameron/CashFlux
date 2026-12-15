// SPDX-License-Identifier: MIT

package acctsort

import "github.com/monstercameron/CashFlux/internal/domain"

// Group is the section an account sits in inside an account picker. Groups are
// declared in the order pickers show them, so comparing two groups compares
// their place in the list.
type Group int

const (
	// GroupBank holds everyday money: checking, debit, savings and cash.
	GroupBank Group = iota
	// GroupCredit holds credit cards and lines of credit.
	GroupCredit
	// GroupLoans holds installment debt: loans, personal loans and mortgages.
	GroupLoans
	// GroupInvestments holds brokerage, retirement and crypto accounts.
	GroupInvestments
	// GroupProperty holds valuation-only assets: property and vehicles.
	GroupProperty
	// GroupOther holds everything else, including utilities and unknown types.
	GroupOther
)

// GroupOf returns the picker group for an account type. An empty or unknown
// type falls into GroupOther, so a new type never disappears from a picker.
func GroupOf(t domain.AccountType) Group {
	switch t {
	case domain.TypeChecking, domain.TypeDebit, domain.TypeSavings, domain.TypeCash:
		return GroupBank
	case domain.TypeCreditCard, domain.TypeLineOfCredit:
		return GroupCredit
	case domain.TypeLoan, domain.TypePersonalLoan, domain.TypeMortgage:
		return GroupLoans
	case domain.TypeInvestment, domain.TypeRetirement, domain.TypeCrypto:
		return GroupInvestments
	case domain.TypeProperty, domain.TypeVehicle:
		return GroupProperty
	default:
		return GroupOther
	}
}

// LabelKey returns the i18n catalog key of the group's heading.
func (g Group) LabelKey() string {
	switch g {
	case GroupBank:
		return "acctGroup.bank"
	case GroupCredit:
		return "acctGroup.credit"
	case GroupLoans:
		return "acctGroup.loans"
	case GroupInvestments:
		return "acctGroup.investments"
	case GroupProperty:
		return "acctGroup.property"
	default:
		return "acctGroup.other"
	}
}
