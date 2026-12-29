// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Nobody has to read a minus: the kind says which side of zero an amount is on.
func TestWhatAnAccountComesTo(t *testing.T) {
	f, api := wealthy(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		in("USD", asset("below", "Below", domain.TypeChecking), -5_00),
		in("USD", asset("house", "House", domain.TypeProperty), 9_000_00),
		in("USD", asset("nothing", "Nothing", domain.TypeChecking), 0),
		in("USD", debt("paid", "Paid", domain.TypeCreditCard, domain.LiabilityPositiveOwed), 0))
	for id, want := range map[string]accounts.Standing{
		"euro":    {Kind: accounts.Holds, Amount: in("EUR", domain.Account{}, 90_00).OpeningBalance},
		"fund":    {Kind: accounts.Holds, Amount: usd(5_000_00)},
		"house":   {Kind: accounts.Worth, Amount: usd(9_000_00)},
		"power":   {Kind: accounts.Owes, Amount: usd(40_00)},
		"visa":    {Kind: accounts.InFavor, Amount: usd(25_00)},
		"below":   {Kind: accounts.BelowZero, Amount: usd(5_00)},
		"nothing": {Kind: accounts.Holds, Amount: usd(0)},
		"paid":    {Kind: accounts.Owes, Amount: usd(0)},
	} {
		if got := details(t, api, id, 30).Standing; got == nil || *got != want {
			t.Errorf("%s: %+v, want %+v", id, got, want)
		}
	}
}

// What was due before today and what ran out before today is past. What is due or runs out today is not.
func TestWhatIsPast(t *testing.T) {
	f, api := wealthy(t)
	account := in("USD", asset("daily", "Daily", domain.TypeChecking), 100_00)
	account.DocRefs = []domain.AccountDocRef{
		{ArtifactID: "over", Label: "over", ExpiresAt: day(17)}, {ArtifactID: "today", Label: "today", ExpiresAt: day(18)}, {ArtifactID: "never", Label: "never"},
	}
	kerneltest.Seed(t, f, kernel.Accounts, account)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "a", Label: "missed", Amount: usd(-1_00), Cadence: domain.CadenceYearly, NextDue: day(17), AccountID: "daily"},
		domain.Recurring{ID: "b", Label: "due", Amount: usd(-1_00), Cadence: domain.CadenceYearly, NextDue: day(18), AccountID: "daily"})
	got := details(t, api, "daily", 30)
	late, over := map[string]bool{}, map[string]bool{}
	for _, coming := range got.Soon {
		late[coming.Name] = coming.Late
	}
	for _, document := range got.Documents {
		over[document.Name] = document.RanOut
	}
	if len(late) != 2 || !late["missed"] || late["due"] {
		t.Errorf("late: %v", late)
	}
	if len(over) != 3 || !over["over"] || over["today"] || over["never"] {
		t.Errorf("ran out: %v", over)
	}
}
