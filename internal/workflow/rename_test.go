// SPDX-License-Identifier: MIT

package workflow

import (
	"slices"
	"testing"
)

func TestConditionNamesAndRename(t *testing.T) {
	cases := []struct {
		name  string
		cond  string
		names []string
		from  string
		to    string
		want  string
		ok    bool
	}{
		{"eq right", `txn_category == "Groceries"`, []string{"Groceries"}, "Groceries", "Food shopping", `txn_category == "Food shopping"`, true},
		{"eq left", `"Groceries" == txn_category`, []string{"Groceries"}, "Groceries", "Market", `"Market" == txn_category`, true},
		{"neq", `txn_category != "Groceries" and txn_abs > 10`, []string{"Groceries"}, "Groceries", "Food", `txn_category != "Food" and txn_abs > 10`, true},
		{"contains ignored", `contains(txn_category, "Groceries")`, nil, "Groceries", "Food", `contains(txn_category, "Groceries")`, false},
		{"other var ignored", `txn_payee == "Groceries"`, nil, "Groceries", "Food", `txn_payee == "Groceries"`, false},
		{"quote refused", `txn_category == "Groceries"`, []string{"Groceries"}, "Groceries", `Bad "name"`, `txn_category == "Groceries"`, false},
		{"two hits", `txn_category == "A" or "A" == txn_category`, []string{"A", "A"}, "A", "B", `txn_category == "B" or "B" == txn_category`, true},
		{"partial ignored", `txn_category == "Groceries extra"`, []string{"Groceries extra"}, "Groceries", "Food", `txn_category == "Groceries extra"`, false},
		{"bad syntax", `txn_category == (`, nil, "Groceries", "Food", `txn_category == (`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ConditionNames(tc.cond, "txn_category"); !slices.Equal(got, tc.names) {
				t.Errorf("ConditionNames = %v, want %v", got, tc.names)
			}
			got, ok := RenameCondition(tc.cond, "txn_category", tc.from, tc.to)
			if got != tc.want || ok != tc.ok {
				t.Errorf("RenameCondition = (%q, %v), want (%q, %v)", got, ok, tc.want, tc.ok)
			}
		})
	}
}
