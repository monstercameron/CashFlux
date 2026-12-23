// SPDX-License-Identifier: MIT

package rules

import (
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestConditionMatches(t *testing.T) {
	tx := TxnView{Text: "Large Coffee at Starbucks", AccountID: "a1", Amount: 3000}

	tests := []struct {
		name string
		cond Condition
		view TxnView
		want bool
	}{
		{"empty condition matches everything", Condition{}, tx, true},
		{"AND keywords all present", Condition{AllKeywords: []string{"coffee", "starbucks"}}, tx, true},
		{"AND keywords one missing fails", Condition{AllKeywords: []string{"coffee", "tea"}}, tx, false},
		{"AND is case-insensitive", Condition{AllKeywords: []string{"LARGE"}}, tx, true},
		{"OR keywords one present", Condition{AnyKeywords: []string{"tea", "coffee"}}, tx, true},
		{"OR keywords none present fails", Condition{AnyKeywords: []string{"tea", "juice"}}, tx, false},
		{"account scope match", Condition{AccountID: "a1"}, tx, true},
		{"account scope mismatch fails", Condition{AccountID: "a2"}, tx, false},
		{"amount within range", Condition{MinAmount: 1000, MaxAmount: 5000}, tx, true},
		{"amount below min fails", Condition{MinAmount: 4000}, tx, false},
		{"amount above max fails", Condition{MaxAmount: 2000}, tx, false},
		{"min only, at/above passes", Condition{MinAmount: 3000}, tx, true},
		{"combo AND + amount + account", Condition{AllKeywords: []string{"coffee"}, MinAmount: 1000, AccountID: "a1"}, tx, true},
		{"combo fails on one part", Condition{AllKeywords: []string{"coffee"}, MaxAmount: 1000}, tx, false},
		{"blank keywords are ignored", Condition{AllKeywords: []string{"  ", ""}, AnyKeywords: []string{""}}, tx, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cond.Matches(tc.view); got != tc.want {
				t.Errorf("Matches = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestMatchConditions covers the C105 structured RuleCondition matching logic.
func TestMatchConditions(t *testing.T) {
	may15 := time.Date(2026, time.May, 15, 10, 0, 0, 0, time.UTC)
	noDate := time.Time{}

	tests := []struct {
		name        string
		conditions  []RuleCondition
		payee       string
		desc        string
		amountMinor int64
		accountID   string
		txnDate     time.Time
		want        bool
	}{
		// 3. Payee contains.
		{
			name:       "payee contains match",
			conditions: []RuleCondition{{Field: ConditionFieldPayee, Op: ConditionOpContains, Value: "starbucks"}},
			payee:      "Starbucks NYC",
			want:       true,
		},
		{
			name:       "payee contains matches inside a word",
			conditions: []RuleCondition{{Field: ConditionFieldPayee, Op: ConditionOpContains, Value: "uber"}},
			payee:      "Huber Market",
			want:       true,
		},
		{
			name:       "payee contains bucks in Starbucks",
			conditions: []RuleCondition{{Field: ConditionFieldPayee, Op: ConditionOpContains, Value: "bucks"}},
			payee:      "Starbucks",
			want:       true,
		},
		{
			name:       "description contains matches a word prefix",
			conditions: []RuleCondition{{Field: ConditionFieldDescription, Op: ConditionOpContains, Value: "whole foods"}},
			desc:       "Whole Foods Market",
			want:       true,
		},
		{
			name:       "description equals rejects a longer value",
			conditions: []RuleCondition{{Field: ConditionFieldDescription, Op: ConditionOpEquals, Value: "whole foods"}},
			desc:       "Whole Foods Market",
			want:       false,
		},
		{
			name:       "payee contains no match",
			conditions: []RuleCondition{{Field: ConditionFieldPayee, Op: ConditionOpContains, Value: "uber"}},
			payee:      "Starbucks NYC",
			want:       false,
		},
		// 4. Description equals (case-insensitive).
		{
			name:       "description equals match",
			conditions: []RuleCondition{{Field: ConditionFieldDescription, Op: ConditionOpEquals, Value: "morning coffee"}},
			desc:       "Morning Coffee",
			want:       true,
		},
		{
			name:       "description equals does not match a substring",
			conditions: []RuleCondition{{Field: ConditionFieldDescription, Op: ConditionOpEquals, Value: "coffee"}},
			desc:       "Morning Coffee",
			want:       false,
		},
		// 5. Amount > condition (greater than in magnitude, in minor units).
		{
			name:        "negative spending amount > 5000 matches by magnitude",
			conditions:  []RuleCondition{{Field: ConditionFieldAmount, Op: ConditionOpGt, Value: "5000"}},
			amountMinor: -7500,
			want:        true,
		},
		{
			name:        "amount > fails",
			conditions:  []RuleCondition{{Field: ConditionFieldAmount, Op: ConditionOpGt, Value: "5000"}},
			amountMinor: 3000,
			want:        false,
		},
		{
			name:        "negative threshold compares by magnitude",
			conditions:  []RuleCondition{{Field: ConditionFieldAmount, Op: ConditionOpGt, Value: "-5000"}},
			amountMinor: -7500,
			want:        true,
		},
		// 6. Amount < condition.
		{
			name:        "amount < passes",
			conditions:  []RuleCondition{{Field: ConditionFieldAmount, Op: ConditionOpLt, Value: "3000"}},
			amountMinor: -2500,
			want:        true,
		},
		{
			name:        "amount < fails",
			conditions:  []RuleCondition{{Field: ConditionFieldAmount, Op: ConditionOpLt, Value: "100"}},
			amountMinor: 500,
			want:        false,
		},
		// 7. Account is / is-not.
		{
			name:       "account is match",
			conditions: []RuleCondition{{Field: ConditionFieldAccount, Op: ConditionOpIs, Value: "acc-123"}},
			accountID:  "acc-123",
			want:       true,
		},
		{
			name:       "account is mismatch",
			conditions: []RuleCondition{{Field: ConditionFieldAccount, Op: ConditionOpIs, Value: "acc-123"}},
			accountID:  "acc-999",
			want:       false,
		},
		{
			name:       "account is-not match",
			conditions: []RuleCondition{{Field: ConditionFieldAccount, Op: ConditionOpIsNot, Value: "acc-123"}},
			accountID:  "acc-999",
			want:       true,
		},
		{
			name:       "account is-not fails when equal",
			conditions: []RuleCondition{{Field: ConditionFieldAccount, Op: ConditionOpIsNot, Value: "acc-123"}},
			accountID:  "acc-123",
			want:       false,
		},
		// 8. Multiple AND conditions: payee contains + amount >.
		{
			name: "AND: payee contains + amount > both match",
			conditions: []RuleCondition{
				{Field: ConditionFieldPayee, Op: ConditionOpContains, Value: "starbucks"},
				{Field: ConditionFieldAmount, Op: ConditionOpGt, Value: "1000"},
			},
			payee:       "Starbucks NYC",
			amountMinor: 1500,
			want:        true,
		},
		{
			name: "AND: payee matches but amount fails",
			conditions: []RuleCondition{
				{Field: ConditionFieldPayee, Op: ConditionOpContains, Value: "starbucks"},
				{Field: ConditionFieldAmount, Op: ConditionOpGt, Value: "5000"},
			},
			payee:       "Starbucks NYC",
			amountMinor: 1500,
			want:        false,
		},
		// 9. Date in-month.
		{
			name:       "in-month match",
			conditions: []RuleCondition{{Field: ConditionFieldDate, Op: ConditionOpInMonth, Value: "2026-05"}},
			txnDate:    may15,
			want:       true,
		},
		{
			name:       "in-month wrong month fails",
			conditions: []RuleCondition{{Field: ConditionFieldDate, Op: ConditionOpInMonth, Value: "2026-06"}},
			txnDate:    may15,
			want:       false,
		},
		{
			name:       "date condition with zero date fails",
			conditions: []RuleCondition{{Field: ConditionFieldDate, Op: ConditionOpInMonth, Value: "2026-05"}},
			txnDate:    noDate,
			want:       false,
		},
		// 10. Date on (exact day).
		{
			name:       "date on match",
			conditions: []RuleCondition{{Field: ConditionFieldDate, Op: ConditionOpOn, Value: "2026-05-15"}},
			txnDate:    may15,
			want:       true,
		},
		{
			name:       "date on wrong day fails",
			conditions: []RuleCondition{{Field: ConditionFieldDate, Op: ConditionOpOn, Value: "2026-05-14"}},
			txnDate:    may15,
			want:       false,
		},
		// 11. Rule with conditions does NOT match when one condition fails (AND).
		{
			name: "three conditions: last fails, whole rule fails",
			conditions: []RuleCondition{
				{Field: ConditionFieldPayee, Op: ConditionOpContains, Value: "uber"},
				{Field: ConditionFieldAccount, Op: ConditionOpIs, Value: "acc-1"},
				{Field: ConditionFieldAmount, Op: ConditionOpLt, Value: "0"},
			},
			payee:       "Uber Eats",
			accountID:   "acc-1",
			amountMinor: 500, // magnitude 500 is not less than zero
			want:        false,
		},
		// 12. Unparseable amount value: safe non-match.
		{
			name:        "unparseable amount returns false, not panic",
			conditions:  []RuleCondition{{Field: ConditionFieldAmount, Op: ConditionOpGt, Value: "not-a-number"}},
			amountMinor: 1000,
			want:        false,
		},
		// 13. Amount == (exact).
		{
			name:        "amount == match",
			conditions:  []RuleCondition{{Field: ConditionFieldAmount, Op: ConditionOpEq, Value: "2500"}},
			amountMinor: -2500,
			want:        true,
		},
		{
			name:        "amount == mismatch",
			conditions:  []RuleCondition{{Field: ConditionFieldAmount, Op: ConditionOpEq, Value: "2500"}},
			amountMinor: -2501,
			want:        false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Rule{Conditions: tc.conditions}.Fits(Facts{Payee: tc.payee, Desc: tc.desc, Amount: money.New(tc.amountMinor, "USD"), AccountID: tc.accountID, Day: tc.txnDate}, "USD")
			if got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAmountConditionsRespectSignAndCurrency(t *testing.T) {
	tests := []struct {
		name, txnCurrency, conditionCurrency string
		op                                   ConditionOp
		amount, threshold                    int64
		want                                 bool
	}{
		{"negative spending amount compares by magnitude", "USD", "USD", ConditionOpGt, -12_000, 10_000, true},
		{"positive income amount compares by magnitude", "USD", "USD", ConditionOpGt, 12_000, 10_000, true},
		{"same minor units in another currency do not match", "JPY", "USD", ConditionOpGt, -12_000, 10_000, false},
		{"currency comparison ignores case and surrounding spaces", "usd", " USD ", ConditionOpGt, -12_000, 10_000, true},
		{"a limit without a currency is one in the household's", "JPY", "", ConditionOpGt, -12_000, 10_000, false},
		{"negative threshold compares by magnitude", "USD", "USD", ConditionOpGt, -12_000, -10_000, true},
		{"minimum int amount does not overflow", "USD", "USD", ConditionOpGt, -1 << 63, 9_000_000_000_000_000_000, true},
		{"minimum int threshold does not overflow", "USD", "USD", ConditionOpEq, 1<<63 - 1, -1 << 63, true},
		{"minimum int magnitudes saturate safely", "USD", "USD", ConditionOpGt, -1 << 63, 1<<63 - 1, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			condition := RuleCondition{Field: ConditionFieldAmount, Op: tc.op, Value: strconv.FormatInt(tc.threshold, 10), Currency: tc.conditionCurrency}
			got := Rule{Conditions: []RuleCondition{condition}}.Fits(Facts{Amount: money.New(tc.amount, tc.txnCurrency)}, "USD")
			if got != tc.want {
				t.Fatalf("match = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFlowConditionsDistinguishInflowsFromOutflows(t *testing.T) {
	tests := []struct {
		name   string
		amount int64
		op     ConditionOp
		value  string
		want   bool
	}{
		{"spending is an outflow", -5_000, ConditionOpEquals, "outflow", true},
		{"refund is an inflow", 5_000, ConditionOpEquals, "inflow", true},
		{"outflow does not match inflow", -5_000, ConditionOpEquals, "inflow", false},
		{"inflow does not match outflow", 5_000, ConditionOpEquals, "outflow", false},
		{"zero has no flow direction", 0, ConditionOpEquals, "inflow", false},
		{"flow value comparison ignores case and spaces", 1, ConditionOpEquals, " INFLOW ", true},
		{"unsupported flow operator does not match", -1, ConditionOpGt, "outflow", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			condition := RuleCondition{Field: ConditionFieldFlow, Op: tc.op, Value: tc.value}
			got := Rule{Conditions: []RuleCondition{condition}}.Fits(Facts{Amount: money.New(tc.amount, "USD")}, "USD")
			if got != tc.want {
				t.Fatalf("match = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestPayeeConditionMatchesCleanedForm locks the commercial-parity contract:
// a payee condition written against the CLEANED merchant name matches the raw
// processor descriptor, and one written against the raw form still matches.
func TestPayeeConditionMatchesCleanedForm(t *testing.T) {
	raw := "SQ *BLUE BOTTLE COFFEE #47"
	tests := []struct {
		name  string
		op    ConditionOp
		value string
		want  bool
	}{
		{"contains cleaned name", ConditionOpContains, "Blue Bottle Coffee", true},
		{"contains raw fragment", ConditionOpContains, "SQ *BLUE", true},
		{"equals cleaned name", ConditionOpEquals, "Blue Bottle Coffee", true},
		{"no match", ConditionOpContains, "Chipotle", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			conds := []RuleCondition{{Field: ConditionFieldPayee, Op: tc.op, Value: tc.value}}
			got := Rule{Conditions: conds}.Fits(Facts{Payee: raw}, "USD")
			if got != tc.want {
				t.Fatalf("%q with %q %s: got %v, want %v", raw, tc.value, tc.op, got, tc.want)
			}
		})
	}
}

// A rule with the tidy name of a merchant fits what a card processor makes of it.
func TestTextFitsCleanedPayee(t *testing.T) {
	bought := Facts{Payee: "SQ *BLUE BOTTLE COFFEE #47"}
	if !(Rule{Match: "blue bottle coffee"}).Fits(bought, "USD") {
		t.Error("the tidy name does not fit")
	}
	if (Rule{Match: "chipotle"}).Fits(bought, "USD") {
		t.Error("another merchant fits")
	}
}

// A household that gave a merchant a name of its own can write rules with that name, and the
// rules written with the bank's name keep working.
func TestTextFitsTheNameTheHouseholdGave(t *testing.T) {
	bought := Facts{Payee: "SQ *BBC 47", Shown: "Corner cafe"}
	for text, want := range map[string]bool{"corner cafe": true, "cafe": true, "bbc": true, "orner": false} {
		if got := (Rule{Match: text}).Fits(bought, "USD"); got != want {
			t.Errorf("%q: got %v, want %v", text, got, want)
		}
	}
}
