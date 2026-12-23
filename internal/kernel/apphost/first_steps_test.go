// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/help"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Home, Help and Setup say the same about the first steps, whichever records there are (#615). An
// archived account is none to plan with (#738).
func TestFirstStepsAreTheSameEverywhere(t *testing.T) {
	cash := domain.Account{ID: "a", Name: "Cash", Currency: "USD", Type: domain.TypeCash, Class: domain.ClassAsset, OwnerID: domain.GroupOwnerID}
	for mask := range 32 {
		_, host := emptyHost(t)
		if _, err := host.Kernel.Do(t.Context(), kernel.Command{Name: "test.steps", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			var failed [4]error
			if mask&1 != 0 {
				cash.Archived = mask&16 != 0
				failed[0] = kernel.Put(tx, kernel.Accounts, cash)
			}
			if mask&2 != 0 {
				failed[1] = kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "t", AccountID: "a", Date: tx.Today(), Amount: money.New(-100, "USD")})
			}
			if mask&4 != 0 {
				failed[2] = kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "b", Name: "Food", Period: domain.PeriodMonthly, Limit: money.New(100, "USD")})
			}
			if mask&8 != 0 {
				failed[3] = kernel.Put(tx, kernel.Goals, domain.Goal{ID: "g", Name: "Trip", TargetAmount: money.New(100, "USD")})
			}
			return errors.Join(failed[:]...)
		}}); err != nil {
			t.Fatal(err)
		}
		home, homeErr := host.Dashboard.Page(t.Context(), dashboard.View{})
		helps, helpErr := host.Help.Page(t.Context())
		steps, setupErr := host.Setup.Page(t.Context(), setup.View{})
		if err := errors.Join(homeErr, helpErr, setupErr); err != nil {
			t.Fatal(err)
		}
		done := map[help.StepID]bool{help.StepAccount: home.Setup.Account, help.StepTransaction: home.Setup.Transaction, help.StepBudget: home.Setup.Budget, help.StepGoal: home.Setup.Goal}
		if want := mask&1 != 0 && mask&16 == 0; home.Setup.Account != want {
			t.Errorf("%05b: the account counts as done %v", mask, home.Setup.Account)
		}
		if home.Setup.Done() != (len(helps.Steps) == 0) {
			t.Errorf("%05b: Home %+v, Help %+v", mask, home.Setup, helps.Steps)
		}
		ahead := map[help.StepID]bool{}
		for _, step := range steps.Ahead {
			ahead[help.StepID(step)] = true
		}
		for _, state := range steps.Steps { // adding an account is a step of Setup itself
			if state.Step == setup.Accounts {
				ahead[help.StepAccount] = !state.Done
			}
		}
		for _, step := range helps.Steps {
			if step.Done != done[step.ID] || step.Done == ahead[step.ID] {
				t.Errorf("%05b: %s is done %v in Help, %v on Home, ahead %v in Setup", mask, step.ID, step.Done, done[step.ID], ahead[step.ID])
			}
		}
	}
}
