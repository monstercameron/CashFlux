// SPDX-License-Identifier: MIT

// Package debtplan says what the household's accounts owe, for the checks of Smart. The pages ask the
// kernel areas debt and loans.
package debtplan

// Debt is what an account owes, in the household's base currency.
type Debt struct {
	ID           string
	Name         string
	BalanceMinor int64
	APRPct       float64
	// MinPaymentMinor is what is paid each month. Zero means unknown.
	MinPaymentMinor int64
}
