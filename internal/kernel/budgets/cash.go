// SPDX-License-Identifier: MIT

package budgets

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/safespend"
)

// CashShort says that nothing in the accounts is free to spend up to Until, whatever the budgets still allow. Home
// names the same amount, because both ask saving.Book.ToSpend.
type CashShort struct {
	For Claim
	// By is how much is missing. It is zero for ClaimAll.
	By    kernel.Total
	Until time.Time
}

// Claim is what the money in the accounts is needed for before anything can be spent.
type Claim string

const (
	// ClaimBills: what is overdrawn and the bills come to more than there is.
	ClaimBills Claim = "short"
	// ClaimAside: only money that is set aside for goals would cover them.
	ClaimAside Claim = "aside"
	// ClaimGoals: they are covered, but not what goals and planned transfers still need.
	ClaimGoals Claim = "goals"
	// ClaimKeep: those are covered as well, but less stays than the household wants to keep.
	ClaimKeep Claim = "keep"
	// ClaimAll: everything is covered, and nothing is left over.
	ClaimAll Claim = "spent"
)

// Unpaid says that overdrawn accounts and bills are not covered, and not only what somebody meant to do.
func (c CashShort) Unpaid() bool { return c.For == ClaimBills || c.For == ClaimAside }

var claims = map[safespend.Verdict]Claim{
	safespend.Short: ClaimBills, safespend.AsideShort: ClaimAside, safespend.GoalsShort: ClaimGoals, safespend.KeepShort: ClaimKeep, safespend.Spent: ClaimAll,
}

// cashShort compares the accounts in view with what they are needed for. It is nil when something is left to spend,
// when nothing can be said about the cash, and for a view that is not about today.
func (p picture) cashShort(book saving.Book) (*CashShort, error) {
	if p.phase() != Current {
		return nil, nil
	}
	view := book.ViewOf(p.member)
	if known, err := book.CashKnown(view.Account); err != nil || !known {
		return nil, err
	}
	spend, err := book.ToSpend(view)
	claim, short := claims[spend.Verdict]
	if err != nil || !short {
		return nil, err
	}
	return &CashShort{For: claim, By: kernel.Total{Amount: spend.Lacking, Missing: spend.Left.Missing}, Until: spend.Until}, nil
}
