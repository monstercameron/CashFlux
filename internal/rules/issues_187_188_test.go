package rules

import "testing"

func TestMergeMatchWithConditionsPreservesMerchant188(t *testing.T) {
	conds := MergeMatchWithConditions("Gym membership", []RuleCondition{
		{Field: ConditionFieldAmount, Op: ConditionOpEq, Value: "5000"},
	})
	r := Rule{Match: "Gym membership", Conditions: conds}
	txns := []TxnCtx{
		{Payee: "Gym membership", AmountMinor: -5000},
		{Payee: "Cinema", AmountMinor: -5000},
		{Payee: "Gym membership", AmountMinor: -7500},
	}
	count, samples := r.SampleMatchingMerchants(txns, 3)
	if count != 1 {
		t.Fatalf("expected exactly 1 match (Gym $50), got %d (%v)", count, samples)
	}
	if len(samples) != 1 || samples[0] != "Gym membership" {
		t.Fatalf("unexpected sample merchants: %v", samples)
	}
}

func TestMoneyInRuleMatchesDepositNotExpense187(t *testing.T) {
	conds := MergeMatchWithConditions("Acme Corp", []RuleCondition{
		{Field: ConditionFieldFlow, Op: ConditionOpEquals, Value: "inflow"},
	})
	r := Rule{Match: "Acme Corp", Conditions: conds, SetCategoryID: "cat-salary"}
	txns := []TxnCtx{
		{Payee: "Acme Corp", AmountMinor: 470000},
		{Payee: "Acme Corp", AmountMinor: -1200},
	}
	if got := r.MatchCountFull(txns); got != 1 {
		t.Fatalf("expected only inflow deposit to match, got %d", got)
	}
}
