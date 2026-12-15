// SPDX-License-Identifier: MIT

package acctsort

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestGroupOfCoversEveryAccountType(t *testing.T) {
	want := map[domain.AccountType]Group{
		domain.TypeChecking:     GroupBank,
		domain.TypeDebit:        GroupBank,
		domain.TypeSavings:      GroupBank,
		domain.TypeCash:         GroupBank,
		domain.TypeCreditCard:   GroupCredit,
		domain.TypeLineOfCredit: GroupCredit,
		domain.TypeLoan:         GroupLoans,
		domain.TypePersonalLoan: GroupLoans,
		domain.TypeMortgage:     GroupLoans,
		domain.TypeInvestment:   GroupInvestments,
		domain.TypeRetirement:   GroupInvestments,
		domain.TypeCrypto:       GroupInvestments,
		domain.TypeProperty:     GroupProperty,
		domain.TypeVehicle:      GroupProperty,
		domain.TypeUtilities:    GroupOther,
		domain.TypeOther:        GroupOther,
		"":                      GroupOther,
		"something_new":         GroupOther,
	}
	for _, typ := range domain.AllAccountTypes {
		if _, ok := want[typ]; !ok {
			t.Errorf("account type %q has no expected group in this test", typ)
		}
	}
	for typ, g := range want {
		if got := GroupOf(typ); got != g {
			t.Errorf("GroupOf(%q) = %d, want %d", typ, got, g)
		}
	}
}

func TestGroupLabelKeysAreDistinct(t *testing.T) {
	seen := map[string]Group{}
	for g := GroupBank; g <= GroupOther; g++ {
		key := g.LabelKey()
		if prev, dup := seen[key]; dup {
			t.Errorf("groups %d and %d share label key %q", prev, g, key)
		}
		seen[key] = g
	}
}
