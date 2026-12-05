// SPDX-License-Identifier: MIT

package txnprov_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/txnprov"
)

func TestOfWithPayeeAndRuleLabel(t *testing.T) {
	tx := domain.Transaction{
		ID:         "t1",
		AccountID:  "a1",
		Payee:      "QA Person Oak",
		Desc:       "Monthly visit",
		Amount:     money.New(-8500, "USD"),
		Date:       time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC),
		CategoryID: "c-home",
		Source:     domain.TxnSourceImported,
	}
	rs := []rules.Rule{{ID: "r1", Match: "QA Cleaner", SetCategoryID: "c-home"}}

	p := txnprov.OfWithPayee(tx, "QA Cleaner", rs)
	if !p.IsAutomatic() {
		t.Fatalf("expected Automatic provenance, got %+v", p)
	}
	if got := p.RuleLabel(); got != "QA Cleaner" {
		t.Fatalf("RuleLabel() = %q, want %q", got, "QA Cleaner")
	}

	condRule := []rules.Rule{{
		ID:            "r2",
		SetCategoryID: "c-home",
		Conditions: []rules.RuleCondition{
			{Field: rules.ConditionFieldPayee, Op: rules.ConditionOpContains, Value: "QA Cleaner"},
			{Field: rules.ConditionFieldFlow, Op: rules.ConditionOpEquals, Value: "outflow"},
		},
	}}
	p2 := txnprov.OfWithPayee(tx, "QA Cleaner", condRule)
	if got := p2.RuleLabel(); got != "payee contains QA Cleaner & flow equals outflow" {
		t.Fatalf("RuleLabel() for structured rule = %q", got)
	}
}
