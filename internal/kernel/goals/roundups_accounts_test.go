// SPDX-License-Identifier: MIT

package goals_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/roundups"
)

func TestRoundUpsAccountsOnlySpendingPlusSaved(t *testing.T) {
	f := kerneltest.New(t)
	api := goals.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
		domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Currency: "USD", OwnerID: domain.GroupOwnerID},
		domain.Account{ID: "card", Name: "Credit Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OwnerID: domain.GroupOwnerID},
		domain.Account{ID: "cash", Name: "Cash", Type: domain.TypeCash, Currency: "USD", OwnerID: domain.GroupOwnerID},
		domain.Account{ID: "inv", Name: "Brokerage", Type: domain.TypeInvestment, Currency: "USD", OwnerID: domain.GroupOwnerID},
		domain.Account{ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OwnerID: domain.GroupOwnerID},
		domain.Account{ID: "home", Name: "House", Type: domain.TypeProperty, Currency: "USD", OwnerID: domain.GroupOwnerID},
	)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.save-roundup", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		raw, err := (roundups.Rule{AccountIDs: []string{"inv"}}).Encode()
		if err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, roundups.RuleKey, raw)
	}}); err != nil {
		t.Fatal(err)
	}
	got, err := api.RoundUps(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, a := range got.Accounts {
		ids = append(ids, a.ID)
	}
	slices.Sort(ids)
	want := []string{"card", "cash", "chk", "inv", "sav"}
	if !slices.Equal(ids, want) {
		t.Errorf("round-up accounts = %v, want %v", ids, want)
	}
}
