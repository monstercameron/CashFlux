// SPDX-License-Identifier: MIT

// Package payoff works out how a debt is paid off, month by month: one loan with Amortize, and several
// debts at once with BuildPlanChecked. Every page that says when a debt ends uses these two.
//
// Amounts are whole minor units (cents for USD). Rates are yearly percentages, 19.99 for 19.99%.
package payoff
