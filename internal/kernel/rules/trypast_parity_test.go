// SPDX-License-Identifier: MIT

package rules

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/rules"
)

func TestTryPastSkipsDuplicateFillInRefile(t *testing.T) {
	now := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	txns := []domain.Transaction{
		{ID: "t1", AccountID: "a1", Date: now.AddDate(0, 0, -5), Payee: "Acme Coffee", Amount: money.New(-500, "USD")},
		{ID: "t2", AccountID: "a1", Date: now.AddDate(0, 0, -4), Payee: "Acme Coffee", CategoryID: "old", Amount: money.New(-600, "USD")},
	}
	in := ruleapply.Household{
		Rules:      []rules.Rule{{ID: "r1", Match: "acme", SetCategoryID: "food", Order: 1}},
		Categories: []domain.Category{{ID: "food", Name: "Food"}, {ID: "old", Name: "Old"}},
		Accounts:   []domain.Account{{ID: "a1", Name: "Checking", Currency: "USD"}},
	}
	h := &household{
		Household: in, filer: ruleapply.New(in),
		now: now, today: now, since: yearAgo(now),
		transactions: txns,
		categories:   map[string]domain.Category{"food": {ID: "food", Name: "Food"}, "old": {ID: "old", Name: "Old"}},
		accounts:     map[string]string{"a1": "Checking"},
		members:      map[string]string{},
	}
	ref := func(past Past) PastTrial {
		var out PastTrial
		used := map[string]bool{}
		for _, tx := range h.from(past.first(h.today)) {
			if _, changed := h.filer.Refile(tx, ruleapply.FillIn, past.RuleID); changed {
				out.Fillable++
			}
			if past.How == Leave {
				continue
			}
			filed, changed := h.filer.Refile(tx, ruleapply.How(past.How), past.RuleID)
			if !changed {
				continue
			}
			out.Changes++
			out.List = append(out.List, Changed{Transaction: h.transaction(tx), Does: h.difference(tx, filed)})
			if tx.CategoryID != "" {
				used[tx.CategoryID] = true
				if filed.CategoryID != tx.CategoryID {
					out.Replaced++
				}
			}
		}
		if len(used) >= wide {
			out.Categories = len(used)
		}
		return out
	}
	for _, how := range []How{Leave, Fill, Change} {
		past := Past{Since: LastTwelveMonths, How: how}
		if got, want := h.tryPast(past), ref(past); !reflect.DeepEqual(got, want) {
			t.Fatalf("how=%v:\n got=%+v\nwant=%+v", how, got, want)
		}
	}
}
