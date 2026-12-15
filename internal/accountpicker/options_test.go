// SPDX-License-Identifier: MIT

package accountpicker

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/acctsort"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ui"
)

var testAccounts = []domain.Account{
	{ID: "visa", Name: "Visa", Type: domain.TypeCreditCard, Currency: "USD"},
	{ID: "car", Name: "Car loan", Type: domain.TypeLoan, Currency: "USD"},
	{ID: "chk", Name: "checking", Type: domain.TypeChecking, Currency: "USD"},
	{ID: "old", Name: "Old debit", Type: domain.TypeDebit, Archived: true},
	{ID: "amex", Name: "Amex", Type: domain.TypeCreditCard, Currency: "USD"},
}

func headingName(g acctsort.Group) string { return g.LabelKey() }

func TestOptions(t *testing.T) {
	tests := []struct {
		name     string
		selected string
		labelFor LabelFunc
		want     []ui.PickerOption
	}{
		{
			name: "grouped, ordered, archived hidden",
			want: []ui.PickerOption{
				{Value: "chk", Label: "checking", Group: "acctGroup.bank"},
				{Value: "amex", Label: "Amex", Group: "acctGroup.credit"},
				{Value: "visa", Label: "Visa", Group: "acctGroup.credit"},
				{Value: "car", Label: "Car loan", Group: "acctGroup.loans"},
			},
		},
		{
			name:     "selected archived account is kept",
			selected: "old",
			want: []ui.PickerOption{
				{Value: "chk", Label: "checking", Group: "acctGroup.bank"},
				{Value: "old", Label: "Old debit", Group: "acctGroup.bank"},
				{Value: "amex", Label: "Amex", Group: "acctGroup.credit"},
				{Value: "visa", Label: "Visa", Group: "acctGroup.credit"},
				{Value: "car", Label: "Car loan", Group: "acctGroup.loans"},
			},
		},
		{
			name:     "labels are decorated",
			labelFor: func(a domain.Account, base string) string { return base + " (" + a.Currency + ")" },
			want: []ui.PickerOption{
				{Value: "chk", Label: "checking (USD)", Group: "acctGroup.bank"},
				{Value: "amex", Label: "Amex (USD)", Group: "acctGroup.credit"},
				{Value: "visa", Label: "Visa (USD)", Group: "acctGroup.credit"},
				{Value: "car", Label: "Car loan (USD)", Group: "acctGroup.loans"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Options(testAccounts, tt.selected, headingName, tt.labelFor); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Options() =\n %+v\nwant\n %+v", got, tt.want)
			}
		})
	}
}

func TestOptionsWithoutHeadingsAreUngrouped(t *testing.T) {
	for _, o := range Options(testAccounts, "", nil, nil) {
		if o.Group != "" {
			t.Fatalf("option %q has group %q, want none", o.Value, o.Group)
		}
	}
}

func TestSelectedLabel(t *testing.T) {
	opts := Options(testAccounts, "", headingName, nil)
	tests := []struct{ selected, clear, want string }{
		{"visa", "", "Visa"},
		{"", "All accounts", "All accounts"},
		{"", "", ""},
		{"gone", "All accounts", ""},
	}
	for _, tt := range tests {
		if got := SelectedLabel(opts, tt.selected, tt.clear); got != tt.want {
			t.Errorf("SelectedLabel(%q, %q) = %q, want %q", tt.selected, tt.clear, got, tt.want)
		}
	}
}
