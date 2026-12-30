// SPDX-License-Identifier: MIT

package txnclassify

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestTheLinkOfABillDecides(t *testing.T) {
	debt := func(id, name string, least int64) domain.Account {
		return domain.Account{ID: id, Name: name, Class: domain.ClassLiability, Currency: "USD", MinPayment: money.New(least, "USD")}
	}
	closed := debt("closed", "Old car loan", 62000)
	closed.Archived = true
	accounts := []domain.Account{{ID: "checking", Name: "Car fund", Class: domain.ClassAsset, Currency: "USD"}, debt("car", "Car loan", 62000), debt("visa", "Visa", 4000), closed}
	bill := func(change func(*domain.Recurring)) domain.Recurring {
		b := domain.Recurring{ID: "b", Label: "Car payment", Amount: money.New(-62000, "USD"), AccountID: "checking"}
		change(&b)
		return b
	}
	for name, c := range map[string]struct {
		bill domain.Recurring
		want string
	}{
		"nobody said, and it is guessed":          {bill(func(b *domain.Recurring) {}), "car"},
		"nobody said, and it is more":             {bill(func(b *domain.Recurring) { b.Amount.Amount = -70000 }), ""},
		"linked, and it is more":                  {bill(func(b *domain.Recurring) { b.Amount.Amount, b.PaysAccountID = -70000, "car" }), "car"},
		"linked, and it is less":                  {bill(func(b *domain.Recurring) { b.Amount.Amount, b.PaysAccountID = -100, "car" }), "car"},
		"linked, in another currency":             {bill(func(b *domain.Recurring) { b.Amount, b.PaysAccountID = money.New(-300, "EUR"), "car" }), "car"},
		"linked to another than the guess":        {bill(func(b *domain.Recurring) { b.PaysAccountID = "visa" }), "visa"},
		"it pays none":                            {bill(func(b *domain.Recurring) { b.PaysNoDebt = true }), ""},
		"linked to an account that is no debt":    {bill(func(b *domain.Recurring) { b.PaysAccountID, b.AccountID = "checking", "" }), ""},
		"linked to a debt that is closed":         {bill(func(b *domain.Recurring) { b.PaysAccountID = "closed" }), ""},
		"linked to a debt that is gone":           {bill(func(b *domain.Recurring) { b.PaysAccountID = "gone" }), ""},
		"linked to the card that it is paid from": {bill(func(b *domain.Recurring) { b.PaysAccountID, b.AccountID = "visa", "visa" }), ""},
		"it is income":                            {bill(func(b *domain.Recurring) { b.Amount.Amount, b.PaysAccountID = 62000, "car" }), ""},
	} {
		got, ok := DebtPaidBy(c.bill, accounts)
		if got.ID != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q, %v; want %q", name, got.ID, ok, c.want)
		}
	}
	// Two loans that fit alike: nobody guesses, and the link still decides.
	twice := append(accounts, debt("boat", "Car and boat loan", 62000))
	if got, ok := DebtPaidBy(bill(func(*domain.Recurring) {}), twice); ok {
		t.Errorf("guessed %q of two", got.ID)
	}
	if got, _ := DebtPaidBy(bill(func(b *domain.Recurring) { b.PaysAccountID = "boat" }), twice); got.ID != "boat" {
		t.Errorf("the link gives %q", got.ID)
	}
}
