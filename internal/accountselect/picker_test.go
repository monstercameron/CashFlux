// SPDX-License-Identifier: MIT

package accountselect

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func accountIDs(accounts []domain.Account) []string {
	var out []string
	for _, a := range accounts {
		out = append(out, a.ID)
	}
	return out
}

func TestTransferAccountsMatchTheCandidates(t *testing.T) {
	for _, tc := range []struct{ fromID, toID string }{{"", ""}, {"chk", "sav"}, {"travel", "card"}} {
		from, to := TransferAccounts(transferAccounts(), tc.fromID, tc.toID)
		candFrom, candTo := TransferCandidates(transferAccounts(), tc.fromID, tc.toID)
		if !reflect.DeepEqual(accountIDs(from), candidateIDs(candFrom)) || !reflect.DeepEqual(accountIDs(to), candidateIDs(candTo)) {
			t.Fatalf("%+v: accounts %v/%v differ from candidates %v/%v", tc,
				accountIDs(from), accountIDs(to), candidateIDs(candFrom), candidateIDs(candTo))
		}
	}
}

func TestWithCurrency(t *testing.T) {
	for _, tc := range []struct {
		name string
		a    domain.Account
		in   string
		want string
	}{
		{"appends the code", domain.Account{Name: "Savings", Currency: "USD"}, "Savings", "Savings (USD)"},
		{"keeps a disambiguated label", domain.Account{Name: "Savings", Currency: "USD"}, "Savings · Savings", "Savings · Savings (USD)"},
		{"no currency", domain.Account{Name: "Cash"}, "Cash", "Cash"},
		{"name already carries it", domain.Account{Name: "Travel (eur)", Currency: "EUR"}, "Travel (eur)", "Travel (eur)"},
	} {
		if got := WithCurrency(tc.a, tc.in); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestActive(t *testing.T) {
	if got, want := accountIDs(Active(transferAccounts())), []string{"chk", "sav", "k401", "home", "car", "card", "travel"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Active = %v, want %v", got, want)
	}
	if got := Active(nil); len(got) != 0 {
		t.Fatalf("Active(nil) = %v", got)
	}
}

func TestSweepPairAccounts(t *testing.T) {
	accounts := []domain.Account{
		{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Currency: "USD"},
		{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Currency: "USD"},
		{ID: "eur", Name: "Euro", Type: domain.TypeSavings, Currency: "EUR"},
		{ID: "card", Name: "Visa", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD"},
	}
	for _, tc := range []struct {
		name             string
		srcID, dstID     string
		wantFrom, wantTo []string
	}{
		// The euro account has no same-currency partner, so it is not a source.
		{"nothing chosen", "", "", []string{"chk", "sav"}, []string{"chk", "eur", "sav", "card"}},
		{"source chosen", "chk", "", []string{"chk", "sav"}, []string{"sav", "card"}},
		{"destination chosen", "", "card", []string{"chk", "sav"}, []string{"chk", "eur", "sav", "card"}},
		{"euro destination has no source", "", "eur", nil, []string{"chk", "eur", "sav", "card"}},
	} {
		from, to := TransferAccounts(accounts, tc.srcID, tc.dstID)
		gotFrom, gotTo := SweepPairAccounts(from, to, tc.srcID, tc.dstID)
		if !reflect.DeepEqual(accountIDs(gotFrom), tc.wantFrom) || !reflect.DeepEqual(accountIDs(gotTo), tc.wantTo) {
			t.Errorf("%s: from %v to %v, want %v and %v", tc.name, accountIDs(gotFrom), accountIDs(gotTo), tc.wantFrom, tc.wantTo)
		}
	}
}

func TestProtectableAccounts(t *testing.T) {
	protected := map[string]bool{"sav": true}
	got := ProtectableAccounts(transferAccounts(), func(id string) bool { return !protected[id] })
	if want := []string{"chk", "k401", "home", "car", "travel"}; !reflect.DeepEqual(accountIDs(got), want) {
		t.Fatalf("ProtectableAccounts = %v, want %v", accountIDs(got), want)
	}
}
