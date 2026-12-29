// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// What another device does shows in a drawer that is open.
func TestAnOpenAccountKeepsUp(t *testing.T) {
	app, api := household(t, checking(), savings())
	s := open(t, app, api, "/accounts?open=checking")
	s.WaitFor("the balance", has(s, "Everyday Checking holds $2,431.18."))
	move := accounts.Transfer{ID: "elsewhere", FromAccountID: "checking", ToAccountID: "savings", Amount: usd(1_000_00), Day: day(18)}
	if _, err := api.Transfer(t.Context(), move); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the balance after the transfer", has(s, "Everyday Checking holds $1,431.18."))
}

func TestAnOpenAccountThatIsDeletedElsewhere(t *testing.T) {
	app, api := household(t, checking(), savings())
	s := open(t, app, api, "/accounts?open=savings")
	s.WaitFor("the account", has(s, "Rainy Day Savings holds $9,310."))
	if _, err := api.Remove(t.Context(), "savings"); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("what became of it", has(s, "This no longer exists"))
}

// The drawer names the goals that money is set aside for, each with the way to it, and the transfers that wait.
func TestWhatIsSetAsideInAnAccount(t *testing.T) {
	app, api := household(t, checking(), savings())
	kerneltest.Seed(t, app.Fixture, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(500_00), CurrentAmount: usd(60_00),
		Allocations: []domain.GoalAllocation{{AccountID: "savings", Amount: usd(60_00)}}})
	arrives := usd(200_00)
	for id, note := range map[string]string{"named": "Tax money", "unnamed": ""} {
		kerneltest.Seed(t, app.Fixture, kernel.Earmarks, domain.Earmark{ID: id, FromID: "checking", DestinationID: "savings",
			DestinationKind: domain.EarmarkKindAccount, Amount: arrives, Currency: "USD", Arrives: &arrives, Note: note, CreatedAt: day(10)})
	}
	s := open(t, app, api, "/accounts?open=savings")
	s.WaitFor("what is set aside", has(s, "Set aside", "Trip", "Tax money"))
	links := 0
	for _, link := range s.QueryAll(`[role="dialog"] a`) {
		if href, _ := link.Attr("href"); href == "/goals?open=trip" {
			links++
		} else if href == "/goals?open=" {
			t.Error("a transfer that waits leads to a goal without a name")
		}
	}
	if links != 1 {
		t.Errorf("%d ways to the goal", links)
	}
}
