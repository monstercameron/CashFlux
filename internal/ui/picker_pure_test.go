// SPDX-License-Identifier: MIT

package ui

import (
	"reflect"
	"testing"
)

func TestFilterPickerOptions(t *testing.T) {
	options := []PickerOption{
		{Value: "", Label: "Category"},
		{Value: "food", Label: "Food", Secondary: "Home / Food"},
		{Value: "rent", Label: "Rent"},
		{Value: "disabled", Label: "Food disabled", Disabled: true},
		{Value: "create", Label: "Create", Create: true},
	}
	for _, test := range []struct {
		name  string
		query string
		want  []string
	}{
		{name: "all non-placeholder options", want: []string{"food", "rent", "disabled"}},
		{name: "case-insensitive label match", query: "fOo", want: []string{"food", "disabled"}},
		{name: "secondary path match", query: "home", want: []string{"food"}},
		{name: "no match", query: "missing", want: []string{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			gotOptions := FilterPickerOptions(options, test.query)
			got := make([]string, len(gotOptions))
			for index, option := range gotOptions {
				got[index] = option.Value
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("FilterPickerOptions(%q) = %v, want %v", test.query, got, test.want)
			}
		})
	}
}

func TestPickerNavigation(t *testing.T) {
	options := []PickerOption{{Value: "a"}, {Value: "b", Disabled: true}, {Value: "c"}}
	for _, test := range []struct {
		name    string
		current int
		delta   int
		want    int
	}{
		{name: "first forward", current: -1, delta: 1, want: 0},
		{name: "skip disabled", current: 0, delta: 1, want: 2},
		{name: "wrap forward", current: 2, delta: 1, want: 0},
		{name: "wrap backward", current: 0, delta: -1, want: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := PickerNextIndex(options, test.current, test.delta); got != test.want {
				t.Fatalf("PickerNextIndex() = %d, want %d", got, test.want)
			}
		})
	}
	if got := PickerActiveIndex([]PickerOption{{Disabled: true}}); got != -1 {
		t.Fatalf("PickerActiveIndex() = %d, want -1", got)
	}
}

func TestPickerOptionID(t *testing.T) {
	if got := PickerOptionID("category", 12); got != "category-option-12" {
		t.Fatalf("PickerOptionID() = %q", got)
	}
}

func TestPickerSections(t *testing.T) {
	tests := []struct {
		name    string
		options []PickerOption
		want    []PickerSection
	}{
		{name: "empty", options: nil, want: nil},
		{name: "ungrouped is one section", options: []PickerOption{{Value: "a"}, {Value: "b"}}, want: []PickerSection{{Start: 0, End: 2}}},
		{
			name: "runs of the same group",
			options: []PickerOption{
				{Value: "clear"},
				{Value: "a", Group: "Bank"}, {Value: "b", Group: "Bank"},
				{Value: "c", Group: "Cards"},
			},
			want: []PickerSection{{Start: 0, End: 1}, {Group: "Bank", Start: 1, End: 3}, {Group: "Cards", Start: 3, End: 4}},
		},
		{
			name: "filtering drops empty groups",
			options: FilterPickerOptions([]PickerOption{
				{Value: "a", Label: "Amex", Group: "Cards"}, {Value: "b", Label: "Chase", Group: "Bank"},
			}, "chase"),
			want: []PickerSection{{Group: "Bank", Start: 0, End: 1}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PickerSections(tt.options); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("PickerSections() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestWithClearOption(t *testing.T) {
	options := []PickerOption{{Value: "a", Label: "A"}}
	if got := WithClearOption(options, ""); !reflect.DeepEqual(got, options) {
		t.Errorf("empty label changed options: %+v", got)
	}
	got := WithClearOption(options, "All accounts")
	if len(got) != 2 || got[0].Label != "All accounts" || got[1].Value != "a" {
		t.Fatalf("WithClearOption = %+v", got)
	}
	if listed := FilterPickerOptions(got, "all"); len(listed) != 1 || PickerCommitValue(listed[0].Value) != "" {
		t.Errorf("clear option is not listed or does not commit empty: %+v", listed)
	}
	if PickerCommitValue("a") != "a" {
		t.Error("PickerCommitValue changed a real value")
	}
}

func TestPickerSelectedIndex(t *testing.T) {
	options := WithClearOption([]PickerOption{{Value: "a"}, {Value: "b"}, {Value: "c", Disabled: true}}, "None")
	tests := []struct {
		selected string
		want     int
	}{
		{"b", 2},
		{"", 0},
		{"c", 0},
		{"gone", 0},
	}
	for _, tt := range tests {
		if got := PickerSelectedIndex(options, tt.selected); got != tt.want {
			t.Errorf("PickerSelectedIndex(%q) = %d, want %d", tt.selected, got, tt.want)
		}
	}
	if got := PickerSelectedIndex([]PickerOption{{Value: "a"}, {Value: "b"}}, ""); got != 0 {
		t.Errorf("no clear choice and no selection = %d, want first option", got)
	}
}
