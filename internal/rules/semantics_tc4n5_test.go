package rules

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestLegacyRuleMigrationPreservesAmountBehavior(t *testing.T) {
	legacy := []Rule{
		{ID: "spend", Conditions: []RuleCondition{{Field: ConditionFieldAmount, Op: ConditionOpLt, Value: "-5000"}}},
		{ID: "refund", Conditions: []RuleCondition{{Field: ConditionFieldAmount, Op: ConditionOpGt, Value: "5000"}}},
		{ID: "cross-zero", Conditions: []RuleCondition{{Field: ConditionFieldAmount, Op: ConditionOpGt, Value: "-5000"}}},
		{ID: "merchant", Match: "netflix"},
	}
	migrated, changed := MigrateLegacyRuleSemantics(legacy)
	if !changed {
		t.Fatal("legacy rules did not migrate")
	}
	for _, tc := range []struct {
		id     string
		amount int64
		want   bool
	}{
		{"spend", -8_000, true}, {"spend", -1_000, false}, {"spend", 8_000, false},
		{"refund", 8_000, true}, {"refund", -8_000, false},
		{"cross-zero", -4_000, true}, {"cross-zero", -6_000, false}, {"cross-zero", 9_000, true},
	} {
		var candidate Rule
		for _, r := range migrated {
			if r.ID == tc.id {
				candidate = r
			}
		}
		got := candidate.Fits(Facts{Amount: money.New(tc.amount, "USD")}, "USD")
		if got != tc.want {
			t.Errorf("%s amount %d matched %v, want %v", tc.id, tc.amount, got, tc.want)
		}
	}
	again, changed := MigrateLegacyRuleSemantics(migrated)
	if changed {
		t.Fatal("migration was not idempotent")
	}
	if len(again[0].Conditions) != 2 || again[2].Conditions[0].Field != ConditionFieldLegacySignedAmount {
		t.Fatalf("second migration changed saved semantics: %+v", again)
	}
}

func TestWordStartMatchingHandlesLeftBoundaryAndCJK(t *testing.T) {
	for _, tc := range []struct {
		text, pattern string
		want          bool
	}{
		{"Rental car SFO", "rent", true},
		{"CHASE CREDIT CRD AUTOPAY", "auto", true},
		{"上海星巴克咖啡", "星巴克", true},
		{"渋谷のセブンイレブン", "セブンイレブン", true},
		{"СУПЕР 12", "супер", true},
		{"МОСУПЕР", "супер", false},
		{"AMAZON.COM", ".com", true},
		{"STORE#47", "#47", true},
		{"POS1234NETFLIX", "netflix", false},
		{"UberEats dinner", "uber", true},
		{"UBER *TRIP", "uber", true},
		{"Huber ride", "uber", false},
		{"Kuberbank", "uber", false},
	} {
		if got := (Rule{Match: tc.pattern}).Fits(Facts{Payee: tc.text}, "USD"); got != tc.want {
			t.Errorf("%q with %q: got %v, want %v", tc.text, tc.pattern, got, tc.want)
		}
	}
}
