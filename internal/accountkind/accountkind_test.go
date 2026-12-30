// SPDX-License-Identifier: MIT

package accountkind_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/domain"
)

var today = time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)

func TestEveryTypeHasAKind(t *testing.T) {
	want := map[domain.AccountType]accountkind.Kind{
		domain.TypeChecking: accountkind.Cash, domain.TypeDebit: accountkind.Cash,
		domain.TypeSavings: accountkind.Cash, domain.TypeCash: accountkind.Cash,
		domain.TypeCreditCard: accountkind.Cards, domain.TypeLineOfCredit: accountkind.Cards,
		domain.TypeLoan: accountkind.Loans, domain.TypePersonalLoan: accountkind.Loans, domain.TypeMortgage: accountkind.Loans,
		domain.TypeInvestment: accountkind.Invested, domain.TypeRetirement: accountkind.Invested, domain.TypeCrypto: accountkind.Invested,
		domain.TypeProperty: accountkind.Property, domain.TypeVehicle: accountkind.Property,
		domain.TypeUtilities: accountkind.Other, domain.TypeOther: accountkind.Other, "barter": accountkind.Other,
	}
	for accountType, kind := range want {
		if got := accountkind.OfType(accountType); got != kind {
			t.Errorf("%s is %s, want %s", accountType, got, kind)
		}
		if !slices.Contains(accountkind.All(), kind) {
			t.Errorf("%s has no place in the order", kind)
		}
	}
}

// What people own comes before what they owe, on every page. Other stood before Cards and Loans, although it is what is
// left over.
func TestTheOrderFollowsTheTwoSides(t *testing.T) {
	want := []accountkind.Kind{accountkind.Cash, accountkind.Locked, accountkind.Invested, accountkind.Property,
		accountkind.Cards, accountkind.Loans, accountkind.Other}
	if got := accountkind.All(); !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
}

func TestABillHasNoBalanceToConfirm(t *testing.T) {
	if accountkind.Confirmable(domain.Account{Type: domain.TypeUtilities}) || !accountkind.Confirmable(domain.Account{Type: domain.TypeSavings}) {
		t.Error("only a utilities account stands for a bill")
	}
}

func TestWhatCounts(t *testing.T) {
	savings := domain.Account{Type: domain.TypeSavings, Class: domain.ClassAsset}
	card := domain.Account{Type: domain.TypeCreditCard, Class: domain.ClassLiability}
	with := func(a domain.Account, change func(*domain.Account)) domain.Account { change(&a); return a }
	locked := with(savings, func(a *domain.Account) { a.LockUntil = today.AddDate(0, 0, 1) })
	for _, tt := range []struct {
		name      string
		account   domain.Account
		stated    int64
		kind      accountkind.Kind
		counts    bool
		spendable bool
	}{
		{"savings", savings, 5, accountkind.Cash, true, true},
		{"empty savings", savings, 0, accountkind.Cash, true, true},
		{"overdrawn", savings, -5, accountkind.Cash, true, false},
		{"locked", locked, 5, accountkind.Locked, true, false},
		{"lock that ran out", with(locked, func(a *domain.Account) { a.LockUntil = today }), 5, accountkind.Cash, true, true},
		{"archived", with(savings, func(a *domain.Account) { a.Archived = true }), 5, accountkind.Cash, false, false},
		{"left out by choice", with(savings, func(a *domain.Account) { a.ExcludeFromNetWorth = true }), 5, accountkind.Cash, false, false},
		{"card", card, -5, accountkind.Cards, true, false},
		{"paid card", card, 0, accountkind.Cards, true, false},
		{"overpaid card", card, 5, accountkind.Cards, true, false},
	} {
		if got := accountkind.Of(tt.account, today); got != tt.kind {
			t.Errorf("%s: kind %s", tt.name, got)
		}
		if got := accountkind.Counts(tt.account); got != tt.counts {
			t.Errorf("%s: counts %v", tt.name, got)
		}
		if got := accountkind.Spendable(tt.account, tt.stated, today); got != tt.spendable {
			t.Errorf("%s: spendable %v", tt.name, got)
		}
	}
}
