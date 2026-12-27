// SPDX-License-Identifier: MIT

package accounts_test

import (
	"math"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestAccountsRefuseAmountsAboveMax(t *testing.T) {
	f, api := household(t)
	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)

	// 1. Add: opening balance via Details.Opening and via Start.
	for name, draft := range map[string]accounts.Draft{
		"opening over max": func() accounts.Draft {
			d := wallet()
			d.ID, d.Name, d.Opening = "a1", "A1", usd(over)
			return d
		}(),
		"opening below -max": func() accounts.Draft {
			d := wallet()
			d.ID, d.Name, d.Opening = "a2", "A2", usd(-over)
			return d
		}(),
		"start over max": func() accounts.Draft {
			d := wallet()
			d.ID, d.Name, d.Opening = "a3", "A3", usd(0)
			d.Start = &accounts.Start{Amount: usd(quad)}
			return d
		}(),
		"credit limit over max": {
			ID: "c1",
			Details: accountedit.Details{
				Name: "Big Card", Type: domain.TypeCreditCard, OwnerID: "ana", Currency: "USD",
				CreditLimit: usd(over),
			},
		},
		"min payment over max": {
			ID: "c2",
			Details: accountedit.Details{
				Name: "Big Min", Type: domain.TypeCreditCard, OwnerID: "ana", Currency: "USD",
				MinPayment: usd(over),
			},
		},
	} {
		if _, err := api.Add(t.Context(), draft); err == nil {
			t.Errorf("%s: accepted oversized amount", name)
		} else if codes := problemCodes(t, err); !slices.ContainsFunc(codes, func(c string) bool {
			return c == string(accountedit.FieldOpening)+"="+accounts.ProblemTooLarge ||
				c == string(accountedit.FieldCreditLimit)+"="+accounts.ProblemTooLarge ||
				c == string(accountedit.FieldMinPayment)+"="+accounts.ProblemTooLarge
		}) {
			t.Errorf("%s: got %v, want ProblemTooLarge", name, codes)
		}
	}

	// Boundary: opening balance exactly at MaxMinor is accepted.
	atMax := wallet()
	atMax.ID, atMax.Name, atMax.Opening = "at-max", "At Max", usd(money.MaxMinor)
	if _, err := api.Add(t.Context(), atMax); err != nil {
		t.Fatalf("Add at MaxMinor: %v", err)
	}

	// Seed two cash accounts for balance and transfer tests.
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "from", Name: "From", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"},
		domain.Account{ID: "to", Name: "To", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD"},
	)

	// 2. SetBalance / PreviewBalance refuse targets exceeding MaxMinor.
	for name, update := range map[string]accounts.BalanceUpdate{
		"over max":    {EntryID: "b1", Target: usd(over)},
		"below -max":  {EntryID: "b2", Target: usd(-over)},
		"owed maxInt": {EntryID: "b3", Target: usd(math.MaxInt64), Owed: true},
		"quadrillion": {EntryID: "b4", Target: usd(quad)},
	} {
		if _, err := api.PreviewBalance(t.Context(), "from", update); err == nil {
			t.Errorf("PreviewBalance %s: accepted oversized target", name)
		} else if got := problemCodes(t, err); !slices.Equal(got, []string{"balance=" + accounts.ProblemTooLarge}) {
			t.Errorf("PreviewBalance %s: got %v", name, got)
		}
		if _, err := api.SetBalance(t.Context(), "from", update); err == nil {
			t.Errorf("SetBalance %s: accepted oversized target", name)
		} else if got := problemCodes(t, err); !slices.Equal(got, []string{"balance=" + accounts.ProblemTooLarge}) {
			t.Errorf("SetBalance %s: got %v", name, got)
		}
	}

	// 3. Transfer / PreviewTransfer refuse amount, fee, and cross-currency received above MaxMinor.
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "eur", Name: "Euro", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "EUR"},
	)
	feeOver := usd(over)
	recvOver := money.New(over, "EUR")
	for name, tr := range map[string]struct {
		t     accounts.Transfer
		field string
	}{
		"transfer amount 50 quadrillion": {accounts.Transfer{ID: "t1", FromAccountID: "from", ToAccountID: "to", Amount: usd(quad)}, "amount"},
		"transfer amount over max":       {accounts.Transfer{ID: "t2", FromAccountID: "from", ToAccountID: "to", Amount: usd(over)}, "amount"},
		"transfer fee over max":          {accounts.Transfer{ID: "t3", FromAccountID: "from", ToAccountID: "to", Amount: usd(100), Fee: &feeOver}, "fee"},
		"transfer received over max":     {accounts.Transfer{ID: "t4", FromAccountID: "from", ToAccountID: "eur", Amount: usd(100), Received: &recvOver}, "received"},
	} {
		if _, err := api.PreviewTransfer(t.Context(), tr.t); err == nil {
			t.Errorf("PreviewTransfer %s: accepted oversized amount", name)
		} else if got := problemCodes(t, err); !slices.Equal(got, []string{tr.field + "=" + accounts.ProblemTooLarge}) {
			t.Errorf("PreviewTransfer %s: got %v, want %s=%s", name, got, tr.field, accounts.ProblemTooLarge)
		}
		if _, err := api.Transfer(t.Context(), tr.t); err == nil {
			t.Errorf("Transfer %s: accepted oversized amount", name)
		} else if got := problemCodes(t, err); !slices.Equal(got, []string{tr.field + "=" + accounts.ProblemTooLarge}) {
			t.Errorf("Transfer %s: got %v, want %s=%s", name, got, tr.field, accounts.ProblemTooLarge)
		}
	}
}
