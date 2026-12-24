// SPDX-License-Identifier: MIT

package rulesuggest

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/rules"
)

func filer(rs ...rules.Rule) *ruleapply.Filer {
	h := ruleapply.Household{Rules: rs, Currency: "USD"}
	for _, id := range []string{"cafe", "food", "ride", "shop"} {
		h.Categories = append(h.Categories, domain.Category{ID: id, Name: "Category " + id})
	}
	h.Categories = append(h.Categories, domain.Category{ID: "gym", Name: "Iron Gym"})
	return ruleapply.New(h)
}

func bought(n int, payee, category string) []domain.Transaction {
	out := make([]domain.Transaction, n)
	for i := range out {
		out[i] = domain.Transaction{Payee: payee, CategoryID: category, Amount: money.New(-500, "USD")}
	}
	return out
}

func ledger(parts ...[]domain.Transaction) []domain.Transaction {
	var out []domain.Transaction
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}

func TestFind(t *testing.T) {
	transfer := bought(3, "Savings", "shop")
	split := bought(3, "Mall", "shop")
	gym := bought(3, "", "food")
	for i := range transfer {
		transfer[i].TransferAccountID = "savings"
		split[i].Splits = []domain.CategorySplit{{CategoryID: "food"}}
		gym[i].Desc = "Monthly membership"
	}
	small := rules.Rule{ID: "small", SetCategoryID: "cafe", Conditions: []rules.RuleCondition{{Field: rules.ConditionFieldAmount, Op: rules.ConditionOpLt, Value: "1000"}}}
	three := []Idea{{"Bean", "cafe", 3, 3}}
	tests := map[string]struct {
		f    *ruleapply.Filer
		in   []domain.Transaction
		want []Idea
	}{
		"three make a habit":      {filer(), ledger(bought(3, "Bean", "cafe"), bought(2, "Shell", "ride")), three},
		"four in five":            {filer(), ledger(bought(4, "Bean", "cafe"), bought(1, "Bean", "food")), []Idea{{"Bean", "cafe", 4, 5}}},
		"three in four":           {filer(), ledger(bought(3, "Bean", "cafe"), bought(1, "Bean", "food")), nil},
		"best supported first":    {filer(), ledger(bought(3, "Bean", "cafe"), bought(5, "Amazon", "shop")), []Idea{{"Amazon", "shop", 5, 5}, {"Bean", "cafe", 3, 3}}},
		"what a processor adds":   {filer(), bought(3, "SQ *BEAN #47", "cafe"), three},
		"description":             {filer(), gym, []Idea{{"Monthly membership", "food", 3, 3}}},
		"a rule has it":           {filer(rules.Rule{ID: "r", Match: "bean", SetCategoryID: "food"}), bought(3, "Bean", "cafe"), nil},
		"a limit has it":          {filer(small), bought(3, "Bean", "cafe"), nil},
		"a rule that only tags":   {filer(rules.Rule{ID: "r", Match: "bean", SetTags: []string{"x"}}), bought(3, "Bean", "cafe"), three},
		"named like it":           {filer(), bought(3, "Iron Gym", "gym"), nil},
		"named like another":      {filer(), bought(3, "Iron Gym", "shop"), []Idea{{"Iron Gym", "shop", 3, 3}}},
		"a longer name differs":   {filer(), ledger(bought(3, "SQ *UBER", "ride"), bought(3, "Uber Eats", "food")), []Idea{{"Uber Eats", "food", 3, 3}}},
		"a longer name agrees":    {filer(), ledger(bought(3, "Uber", "ride"), bought(3, "Uber Trip", "ride")), []Idea{{"Uber", "ride", 3, 3}, {"Uber Trip", "ride", 3, 3}}},
		"transfers and splits":    {filer(), ledger(transfer, split), nil},
		"no category, too short":  {filer(), ledger(bought(3, "Bean", ""), bought(3, "HM", "shop")), nil},
		"a category that is gone": {filer(), bought(3, "Bean", "gone"), nil},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if got := Find(test.f, test.in); !reflect.DeepEqual(got, test.want) {
				t.Errorf("got %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestForAgreesWithFind(t *testing.T) {
	in := bought(3, "SQ *BEAN #47", "cafe")
	if idea, ok := For(filer(), in, " sq *bean #12 "); !ok || !reflect.DeepEqual([]Idea{idea}, Find(filer(), in)) {
		t.Errorf("got %+v, %v", idea, ok)
	}
	for _, payee := range []string{"", "Shell"} {
		if idea, ok := For(filer(), in, payee); ok {
			t.Errorf("%q has the idea %+v", payee, idea)
		}
	}
}
