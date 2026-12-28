// SPDX-License-Identifier: MIT

package budgets

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/safespend"
)

// CashShort is what the accounts lack for what is overdrawn and for the bills up to Until, whatever the budgets
// still allow. Home names the same amount, because both ask saving.Book.ToSpend.
type CashShort struct {
	By    kernel.Total
	Until time.Time
	// FromAside says that money set aside for goals would cover it.
	FromAside bool
}

// cashShort compares the accounts in view with what has to be paid. It is nil when that is covered, when
// nothing can be said about the cash, and for a view that is not about today.
func (p picture) cashShort(book saving.Book) (*CashShort, error) {
	if p.phase() != Current {
		return nil, nil
	}
	view := book.ViewOf(p.member)
	if known, err := book.CashKnown(view.Account); err != nil || !known {
		return nil, err
	}
	spend, err := book.ToSpend(view)
	if err != nil || spend.Verdict != safespend.Short && spend.Verdict != safespend.AsideShort {
		return nil, err
	}
	return &CashShort{
		By:    kernel.Total{Amount: spend.Lacking, Missing: spend.Left.Missing},
		Until: spend.Until, FromAside: spend.Verdict == safespend.AsideShort,
	}, nil
}
