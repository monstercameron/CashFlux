// SPDX-License-Identifier: MIT

package accounts

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/workflow"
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
	// NoticeHoldingGone says that an investment in a deleted account was deleted too.
	NoticeHoldingGone = "accounts.notice.holdingGone"
	// NoticeHoldingsGone says so of several. Its argument is how many.
	NoticeHoldingsGone = "accounts.notice.holdingsGone"
	// NoticeFileGone says that a file attached to a deleted account was deleted too, because nothing else used it.
	NoticeFileGone = "accounts.notice.fileGone"
	// NoticeFilesGone says so of several. Its argument is how many.
	NoticeFilesGone = "accounts.notice.filesGone"
	// NoticeAutomationGone says that a rule or a workflow named a deleted account, and what becomes of it.
	NoticeAutomationGone = "accounts.notice.automationGone"
	// NoticeAutomationsGone says so of several. Its argument is how many.
	NoticeAutomationsGone = "accounts.notice.automationsGone"
)

// tellWhatGoes says what a person loses with an account besides the account: bills that will not remind any more,
// and money that goals counted on. It has to be asked before Forget.
func tellWhatGoes(tx *kernel.Tx, accountID string) error {
	repeats := 0
	if err := kernel.Each(tx, kernel.Recurring, func(r domain.Recurring) error {
		if r.AccountID == accountID && r.RemovedOn.IsZero() {
			repeats++
		}
		return nil
	}); err != nil {
		return err
	}
	tellCount(tx, repeats, NoticeRepeatGone, NoticeRepeatsGone)
	holdings := 0
	if err := kernel.Each(tx, kernel.Holdings, func(held domain.Holding) error {
		if held.AccountID == accountID {
			holdings++
		}
		return nil
	}); err != nil {
		return err
	}
	tellCount(tx, holdings, NoticeHoldingGone, NoticeHoldingsGone)
	if err := tellGoals(tx, accountID); err != nil {
		return err
	}
	return tellAutomation(tx, accountID)
}

// tellCount says how many of something are concerned: one text for one, another with the number for several.
func tellCount(tx *kernel.Tx, count int, one, several string) {
	switch {
	case count == 1:
		tx.Notify(one)
	case count > 1:
		tx.Notify(several, count)
	}
}

// tellFiles says how many files were deleted with the account.
func tellFiles(tx *kernel.Tx, gone int) { tellCount(tx, gone, NoticeFileGone, NoticeFilesGone) }

// tellAutomation says how many rules, for payments or for spare money, and workflows name the account: Forget changes or
// ends them.
func tellAutomation(tx *kernel.Tx, accountID string) error {
	named := 0
	if err := kernel.Each(tx, kernel.Rules, func(r rules.Rule) error {
		if ruleWithout(&r, accountID) != keep {
			named++
		}
		return nil
	}); err != nil {
		return err
	}
	if err := kernel.Each(tx, kernel.Workflows, func(w workflow.Workflow) error {
		if slices.ContainsFunc(w.Actions, moves(accountID)) {
			named++
		}
		return nil
	}); err != nil {
		return err
	}
	if err := kernel.Each(tx, kernel.SweepRules, func(r domain.SweepRule) error {
		if r.SourceAccountID == accountID || r.DestAccountID == accountID {
			named++
		}
		return nil
	}); err != nil {
		return err
	}
	tellCount(tx, named, NoticeAutomationGone, NoticeAutomationsGone)
	return nil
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
