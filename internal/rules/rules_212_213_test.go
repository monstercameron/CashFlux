// SPDX-License-Identifier: MIT

package rules

import (
	"testing"
	"time"
)

func TestDefaultOpForField(t *testing.T) {
	cases := []struct {
		field ConditionField
		want  ConditionOp
	}{
		{ConditionFieldFlow, ConditionOpEquals},
		{ConditionFieldPayee, ConditionOpContains},
		{ConditionFieldDescription, ConditionOpContains},
		{ConditionFieldAmount, ConditionOpGt},
		{ConditionFieldLegacySignedAmount, ConditionOpGt},
		{ConditionFieldAccount, ConditionOpIs},
		{ConditionFieldDate, ConditionOpInMonth},
		{"", ""},
	}
	for _, tc := range cases {
		if got := DefaultOpForField(tc.field); got != tc.want {
			t.Errorf("DefaultOpForField(%q) = %q, want %q", tc.field, got, tc.want)
		}
	}
}

func TestRulesMatchRenamedDisplayPayee(t *testing.T) {
	rs := []Rule{
		{ID: "r1", Match: "QA Cleaner", SetCategoryID: "c-home"},
		{ID: "r2", Conditions: []RuleCondition{{Field: ConditionFieldPayee, Op: ConditionOpContains, Value: "QA Cleaner"}}, SetCategoryID: "c-home"},
	}
	td := NewTxnDate(time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC))

	// Plain Match rule matches via displayPayee (#213).
	got := FirstMatchFullWhereResolved(rs[:1], "QA Person Oak", "QA Cleaner", "Monthly clean", -8500, "USD", "a1", td, nil)
	if got == nil || got.ID != "r1" {
		t.Fatalf("FirstMatchFullWhereResolved (Match) = %v, want r1", got)
	}
	// Structured payee condition matches via displayPayee (#213).
	gotCond := FirstMatchFullWhereResolved(rs[1:], "QA Person Oak", "QA Cleaner", "Monthly clean", -8500, "USD", "a1", td, nil)
	if gotCond == nil || gotCond.ID != "r2" {
		t.Fatalf("FirstMatchFullWhereResolved (Conditions) = %v, want r2", gotCond)
	}
	// Preview TxnCtx matches via DisplayPayee and returns DisplayPayee as sample label.
	ctxs := []TxnCtx{{Payee: "QA Person Oak", DisplayPayee: "QA Cleaner", Desc: "Monthly clean", AmountMinor: -8500, AccountID: "a1", Date: td}}
	n, samples := rs[0].SampleMatchingMerchants(ctxs, 3)
	if n != 1 || len(samples) != 1 || samples[0] != "QA Cleaner" {
		t.Fatalf("SampleMatchingMerchants = (%d, %v), want (1, [QA Cleaner])", n, samples)
	}
}
