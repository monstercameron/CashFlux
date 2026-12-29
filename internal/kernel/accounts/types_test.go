// SPDX-License-Identifier: MIT

package accounts_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func typesOf(t *testing.T, api accounts.API, id string) []domain.AccountType {
	t.Helper()
	form, err := api.Form(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	var out []domain.AccountType
	for _, choice := range form.Types {
		out = append(out, choice.Type)
	}
	return out
}

func TestTheTypesToChooseFrom(t *testing.T) {
	f, api := household(t)
	power := debt("power", "Power", domain.TypeUtilities, domain.LiabilityPositiveOwed)
	boat := debt("boat", "Boat", domain.TypeOther, domain.LiabilityPositiveOwed)
	kerneltest.Seed(t, f, kernel.Accounts, power, boat, debt("loan", "Loan", domain.TypeLoan, domain.LiabilityPositiveOwed))
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "boat-1", AccountID: "boat", Date: day(5), Amount: usd(5_00)},
		domain.Transaction{ID: "loan-1", AccountID: "loan", Date: day(5), Amount: usd(5_00)})

	every := typesOf(t, api, "")
	for _, known := range domain.AllAccountTypes {
		if slices.Contains(every, known) != (known != domain.TypeUtilities) {
			t.Errorf("a new account can be %s: %v", known, slices.Contains(every, known))
		}
	}
	if got := typesOf(t, api, "power"); len(got) != len(every)+1 || !slices.Contains(got, domain.TypeUtilities) {
		t.Errorf("an account that is a bill cannot stay one: %v", got)
	}
	owned := slices.DeleteFunc(slices.Clone(every), func(k domain.AccountType) bool { return k != domain.TypeOther && k.IsLiability() })
	owedOnly := slices.DeleteFunc(slices.Clone(every), func(k domain.AccountType) bool { return k != domain.TypeOther && !k.IsLiability() })
	for id, want := range map[string][]domain.AccountType{"checking": owned, "loan": owedOnly, "boat": owedOnly} {
		if got := typesOf(t, api, id); !slices.Equal(got, want) {
			t.Errorf("%s has transactions and can become %v, want %v", id, got, want)
		}
	}
}

func TestWhatAFormAsksAboutAType(t *testing.T) {
	_, api := household(t)
	form, err := api.Form(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, choice := range form.Types {
		k := choice.Type
		want := accounts.TypeChoice{
			Type: k, Kind: choice.Kind, EitherSide: k == domain.TypeOther, Valued: k == domain.TypeProperty || k == domain.TypeVehicle,
			Limited:  k == domain.TypeCreditCard || k == domain.TypeLineOfCredit,
			Lockable: accountedit.IsLockable(k),
			Spent:    slices.Contains([]domain.AccountType{domain.TypeChecking, domain.TypeDebit, domain.TypeSavings, domain.TypeCash}, k),
		}
		if choice != want || form.TypeOf(k) != want {
			t.Errorf("%s: %+v, want %+v", k, choice, want)
		}
	}
	if got := form.TypeOf("barter"); got != (accounts.TypeChoice{Type: "barter"}) {
		t.Errorf("a type nobody knows: %+v", got)
	}
}
