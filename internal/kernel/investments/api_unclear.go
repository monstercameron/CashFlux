// SPDX-License-Identifier: MIT

package investments

import (
	"github.com/monstercameron/CashFlux/internal/mainmoney"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Unclear is an account whose older holdings and sales do not say in which currency they are.
type Unclear struct {
	AccountID, Account string
	HoldingIDs         []string
	SaleIDs            []string
	// Entered is what the household counted in when they were entered, which the forms showed, and Currency
	// that of the account.
	Entered, Currency string
	// Readings are what each answer leads to: first those with these two currencies, and when the books do not say
	// what the household counted in, with every other that it has or ever had a rate for (Likely). Then those with
	// any other currency.
	Readings []Reading
}

// Answer says in which currency older amounts are, see mainmoney.Answer.
type Answer = mainmoney.Answer

// Reading is an answer, and what the holdings and sales of Unclear come to with it. An amount is nil when nobody has
// said it.
type Reading struct {
	Answer
	Likely bool
	// Cost and Value are those of the holdings, and Received and Gain those of the sales.
	Cost, Value, Received, Gain *money.Money
}
