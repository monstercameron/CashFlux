// SPDX-License-Identifier: MIT

package planning

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/afford"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
)

// A fund that wants $1,200.00 by the end of the year paid $400.00 this month. The months after this one
// have to bring that back, so they ask for $104.45 and not for the $60.00 of March (#753).
func TestLaterMonthsAskForWhatWasSpentFromAGoal(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(200000)})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "repairs", Name: "Repairs", TargetAmount: usd(120000), CurrentAmount: usd(20000),
		Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, TargetDate: day(12, 31),
		Moves: []domain.GoalMove{{Kind: domain.GoalMoveSpent, Day: day(3, 18), Amount: usd(40000)}}})
	asks, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]int64, error) {
		b, err := saving.Read(r, f.Kernel.Now())
		if err != nil {
			return nil, err
		}
		out, _, err := goalsAsk(b, afford.MaxMonths)
		return out, err
	})
	if err != nil {
		t.Fatal(err)
	}
	// Nine months from April on, and the last one only for what is missing then: $940.00 in all.
	if want := append(slices.Repeat([]int64{10445}, 8), 10440); !slices.Equal(asks, want) {
		t.Errorf("the later months ask for %v, want %v", asks, want)
	}
}
