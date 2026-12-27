// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// The payments that a debt had before stay when something else is edited, and go when it becomes another kind of
// account or gets another currency.
func TestPastPaymentsStayWithTheKindOfDebt(t *testing.T) {
	for name, c := range map[string]struct {
		as    domain.AccountType
		of    func(*accounts.Edit)
		stays bool
	}{
		"a loan with another name":          {domain.TypeLoan, func(e *accounts.Edit) { e.Name = "Old car" }, true},
		"a card with another name":          {domain.TypeCreditCard, func(e *accounts.Edit) { e.Name = "Gold" }, true},
		"a loan that is a checking account": {domain.TypeLoan, func(e *accounts.Edit) { e.Type = domain.TypeChecking }, false},
		"a loan that is a card":             {domain.TypeLoan, func(e *accounts.Edit) { e.Type = domain.TypeCreditCard }, false},
		"a card that is a loan":             {domain.TypeCreditCard, func(e *accounts.Edit) { e.Type = domain.TypeLoan; e.MinPayment = money.New(1_00, "USD") }, false},
		"a loan in euros": {domain.TypeLoan, func(e *accounts.Edit) {
			e.Currency, e.Opening, e.MinPayment = "EUR", money.New(-5_000_00, "EUR"), money.New(600_00, "EUR")
		}, false},
	} {
		t.Run(name, func(t *testing.T) { pastPaymentsAfter(t, c.as, c.of, c.stays) })
	}
}

func pastPaymentsAfter(t *testing.T, as domain.AccountType, of func(*accounts.Edit), stays bool) {
	var now time.Time
	h := debtHouse(t, &now, store.Dataset{})
	change := func(of func(*accounts.Edit)) {
		t.Helper()
		form, err := h.Accounts.Form(t.Context(), "loan")
		if err != nil {
			t.Fatal(err)
		}
		edit := accounts.Edit{Draft: form.Draft, Stamp: form.Stamp}
		edit.ID = "loan"
		of(&edit)
		if _, err := h.Accounts.Edit(t.Context(), edit); err != nil {
			t.Fatal(err)
		}
	}
	change(func(e *accounts.Edit) { e.Type = as })
	change(func(e *accounts.Edit) { e.MinPayment = money.New(600_00, "USD") })
	if len(record(t, h, kernel.Accounts, "loan").PastPayments) == 0 {
		t.Fatal("the payment before is not remembered, so this test shows nothing")
	}
	change(of)
	if past := record(t, h, kernel.Accounts, "loan").PastPayments; len(past) > 0 != stays {
		t.Errorf("the payments before are %+v", past)
	}
}
