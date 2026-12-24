// SPDX-License-Identifier: MIT

package txnprov_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/txnprov"
)

func TestARuleOnTheShownNameExplainsTheRow(t *testing.T) {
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
	for name, rule := range map[string]rules.Rule{
		"text": {ID: "r1", Match: "QA Cleaner", SetCategoryID: "c-home"},
		"limits": {ID: "r2", SetCategoryID: "c-home", Conditions: []rules.RuleCondition{
			{Field: rules.ConditionFieldPayee, Op: rules.ConditionOpContains, Value: "QA Cleaner"},
			{Field: rules.ConditionFieldFlow, Op: rules.ConditionOpEquals, Value: "outflow"},
		}},
	} {
		p := txnprov.Of(tx, ruleapply.New(ruleapply.Household{
			Rules: []rules.Rule{rule}, Currency: "USD", Categories: []domain.Category{{ID: "c-home", Name: "Home"}},
			Names: []domain.PayeeAlias{{ID: "n", RawPayee: "QA Person Oak", Display: "QA Cleaner"}},
		}))
		if got := p.RuleLabel(); !p.IsAutomatic() || got != "QA Cleaner" {
			t.Errorf("%s: got %q in %+v", name, got, p)
		}
	}
}
