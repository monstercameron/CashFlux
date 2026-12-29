// SPDX-License-Identifier: MIT

package accounts

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	// NoticeRepeatGone says that a bill or a regular income was deleted with its account.
	NoticeRepeatGone = "accounts.notice.repeatGone"
	// NoticeRepeatsGone says so of several. Its argument is how many.
	NoticeRepeatsGone = "accounts.notice.repeatsGone"
	// NoticeAsideGone says that what was set aside in a deleted account does not count for its goal any more. Its
	// arguments are the amount and the goal.
	NoticeAsideGone = "accounts.notice.asideGone"
	// NoticeAsidesGone says so of several goals. Its argument is how many.
	NoticeAsidesGone = "accounts.notice.asidesGone"
)

// tellWhatGoes says what a person loses with an account besides the account: bills that will not remind any more,
// and money that goals counted on. It has to be asked before Forget.
func tellWhatGoes(tx *kernel.Tx, accountID string) error {
	repeats := 0
	if err := kernel.Each(tx, kernel.Recurring, func(r domain.Recurring) error {
		if r.AccountID == accountID {
			repeats++
		}
		return nil
	}); err != nil {
		return err
	}
	switch {
	case repeats == 1:
		tx.Notify(NoticeRepeatGone)
	case repeats > 1:
		tx.Notify(NoticeRepeatsGone, repeats)
	}
	return tellGoals(tx, accountID)
}

func tellGoals(tx *kernel.Tx, accountID string) error {
	all, err := goalbook.All(tx, tx.Today())
	if err != nil {
		return err
	}
	goals, first, aside := 0, "", money.Money{}
	for _, g := range all {
		for _, a := range g.Allocations {
			if a.AccountID != accountID || !a.Amount.IsPositive() {
				continue
			}
			if goals++; goals == 1 {
				first, aside = g.Name, a.Amount
			}
		}
	}
	switch {
	case goals == 1:
		tx.Notify(NoticeAsideGone, aside, first)
	case goals > 1:
		tx.Notify(NoticeAsidesGone, goals)
	}
	return nil
}
