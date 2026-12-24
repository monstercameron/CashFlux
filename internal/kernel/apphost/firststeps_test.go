// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/help"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Help and the setup say the same about the first steps of a household, whichever of them it has taken.
func TestHelpAndSetupAgree(t *testing.T) {
	for mask := range 8 {
		for _, account := range []bool{false, true} {
			t.Run(fmt.Sprintf("%03b %v", mask, account), func(t *testing.T) {
				f := kerneltest.New(t)
				kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "member-owner", Name: "Ana", Role: domain.RoleOwner})
				if account {
					kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "a", Name: "Checking", Currency: "USD", Type: domain.TypeChecking, Class: domain.ClassAsset})
				} else if mask&1 != 0 {
					t.Skip("a transaction needs an account")
				}
				if mask&1 != 0 {
					kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "t", AccountID: "a", Date: f.Today(), Amount: money.New(-100, "USD")})
				}
				if mask&2 != 0 {
					kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "b", Name: "Food", Limit: money.New(100, "USD")})
				}
				if mask&4 != 0 {
					kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "g", Name: "Trip", TargetAmount: money.New(100, "USD")})
				}
				first, err := help.New(f.Kernel).Page(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				wizard, err := setup.New(f.Kernel, nil).Page(t.Context(), setup.View{})
				if err != nil {
					t.Fatal(err)
				}
				open := map[string]bool{}
				for _, step := range wizard.Ahead {
					open[string(step)] = true
				}
				for _, step := range wizard.Steps {
					if step.Step == setup.Accounts && !step.Done {
						open[string(help.StepAccount)] = true
					}
				}
				if len(first.Steps) == 0 && len(open) > 0 {
					t.Errorf("Help has no steps, and in the setup %v are open", open)
				}
				for _, step := range first.Steps {
					if step.Done == open[string(step.ID)] {
						t.Errorf("%s: done in Help is %v, and open in the setup is %v", step.ID, step.Done, open[string(step.ID)])
					}
				}
			})
		}
	}
}
