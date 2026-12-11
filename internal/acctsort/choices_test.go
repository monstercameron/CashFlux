// SPDX-License-Identifier: MIT

package acctsort

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestChoices(t *testing.T) {
	accounts := []domain.Account{
		{ID: "v", Name: "Visa", Type: domain.TypeCreditCard},
		{ID: "c2", Name: "Chase", Type: domain.TypeCreditCard},
		{ID: "c1", Name: "Chase", Type: domain.TypeChecking},
		{ID: "old", Name: "Old savings", Type: domain.TypeSavings, Archived: true},
		{ID: "w", Name: "wallet", Type: domain.TypeCash},
	}
	tests := []struct {
		name string
		keep []string
		want []Choice
	}{
		{
			name: "archived left out, duplicate names carry their type",
			want: []Choice{
				{ID: "c1", Label: "Chase · Checking", Group: GroupBank},
				{ID: "w", Label: "wallet", Group: GroupBank},
				{ID: "c2", Label: "Chase · Credit card", Group: GroupCredit},
				{ID: "v", Label: "Visa", Group: GroupCredit},
			},
		},
		{
			name: "kept archived account stays in its group",
			keep: []string{"old"},
			want: []Choice{
				{ID: "c1", Label: "Chase · Checking", Group: GroupBank},
				{ID: "old", Label: "Old savings", Group: GroupBank},
				{ID: "w", Label: "wallet", Group: GroupBank},
				{ID: "c2", Label: "Chase · Credit card", Group: GroupCredit},
				{ID: "v", Label: "Visa", Group: GroupCredit},
			},
		},
		{
			name: "an empty keep id keeps nothing",
			keep: []string{""},
			want: []Choice{
				{ID: "c1", Label: "Chase · Checking", Group: GroupBank},
				{ID: "w", Label: "wallet", Group: GroupBank},
				{ID: "c2", Label: "Chase · Credit card", Group: GroupCredit},
				{ID: "v", Label: "Visa", Group: GroupCredit},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Choices(accounts, tt.keep...); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Choices() =\n %+v\nwant\n %+v", got, tt.want)
			}
		})
	}
}

func TestChoicesSameNameSameTypeHasNoCue(t *testing.T) {
	got := Choices([]domain.Account{
		{ID: "b", Name: "Checking", Type: domain.TypeChecking},
		{ID: "a", Name: "checking ", Type: domain.TypeChecking},
	})
	for _, c := range got {
		if c.Label != "Checking" && c.Label != "checking " {
			t.Errorf("label %q gained a type cue; want the name unchanged", c.Label)
		}
	}
}

func TestTypeCue(t *testing.T) {
	for in, want := range map[domain.AccountType]string{
		domain.TypeCreditCard: "Credit card", domain.TypeChecking: "Checking", "": "Other",
	} {
		if got := TypeCue(in); got != want {
			t.Errorf("TypeCue(%q) = %q, want %q", in, got, want)
		}
	}
}
