// SPDX-License-Identifier: MIT

package appstate

import (
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurdiscover"
	"github.com/monstercameron/CashFlux/internal/recurringreview"
)

// CandidateAmount returns the signed recurring amount for a discovered
// candidate in its own currency when all evidence charges share one non-base
// currency (#535).
func (a *App) CandidateAmount(c recurdiscover.Candidate, base string) money.Money {
	return recurringreview.CandidateAmount(c, a.Transactions(), a.Settings().RatesIn(base))
}
