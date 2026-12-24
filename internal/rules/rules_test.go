// SPDX-License-Identifier: MIT

package rules

import "testing"

func TestCategory(t *testing.T) {
	rs := []Rule{
		{ID: "none", SetCategoryID: "ignored"},
		{ID: "tag", Match: "coffee", SetTags: []string{"treats"}},
		{ID: "large", SetCategoryID: "large", Conditions: []RuleCondition{{Field: ConditionFieldAmount, Op: ConditionOpLt, Value: "900"}}},
		{ID: "cafe", Match: "coffee", SetCategoryID: "cafe"},
		{ID: "ride", Match: "uber", SetCategoryID: "transport"},
	}
	for _, test := range []struct{ payee, desc, want string }{
		{"Starbucks", "Morning COFFEE", "cafe"},
		{"Uber trip", "", "transport"},
		{"Grocery store", "veg", ""},
	} {
		if got := Category(rs, test.payee, test.desc); got != test.want {
			t.Errorf("%s %s: got %q, want %q", test.payee, test.desc, got, test.want)
		}
	}
}

func TestRuleMatchUsesLeftWordBoundary(t *testing.T) {
	for _, tc := range []struct {
		name  string
		match string
		text  string
		want  bool
	}{
		{"matches at a word start", "rent", "Rent payment", true},
		{"does not match inside Current", "rent", "Current Electric", false},
		{"does not match inside Currents", "rent", "Currents Coffee", false},
		{"does not match inside Parent", "rent", "Parent Teacher Assoc", false},
		{"matches into the rest of a word", "rent", "Rental car SFO", true},
		{"matches after punctuation", "rent", "SQ *RENT #4", true},
		{"matches merchant name", "uber", "Uber ride", true},
		{"matches merchant name prefix", "uber", "UberEats dinner", true},
		{"matches uppercase merchant descriptor", "uber", "UBER *TRIP", true},
		{"matches after a hyphen", "uber", "pay-uber", true},
		{"does not match inside Huber", "uber", "Huber", false},
		{"does not match inside Kuberbank", "uber", "Kuberbank", false},
		{"matches multi-word pattern at word start", "whole foods", "Whole Foods Market", true},
		{"unicode word prefix matches", "über", "Überweisung", true},
		{"unicode letter prevents an inner match", "uber", "Käseuberweisung", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Rule{Match: tc.match}.Fits(Facts{Payee: tc.text}, "USD")
			if got != tc.want {
				t.Fatalf("rule matched=%v, want %v", got, tc.want)
			}
		})
	}
}
