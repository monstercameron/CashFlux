// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"

	"github.com/monstercameron/CashFlux/internal/catsuggest"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/rules"
)

// readFiler returns what applies the household's rules to a transaction.
func readFiler(r kernel.Reader) (*ruleapply.Filer, error) {
	household, err := kernelread.Rules(r)
	if err != nil {
		return nil, err
	}
	return ruleapply.New(household), nil
}

// rulesOf returns what applies the household's rules, read once.
func (b *books) rulesOf() (*ruleapply.Filer, error) {
	if b.filer == nil {
		var err error
		if b.filer, err = readFiler(b.r); err != nil {
			return nil, err
		}
	}
	return b.filer, nil
}

type habitWay struct {
	shop    string
	comesIn bool
}

type habitsLookup func(shop string, comesIn bool) (kernelread.Habit, bool)

func (b *books) habitsOf() (habitsLookup, error) {
	if b.habits != nil {
		return b.habits, nil
	}
	lookup, err := kernel.Cached(b.r, "transactions.habits", "", habitsDeps, nil, b.buildHabits)
	if err != nil {
		return nil, err
	}
	b.habits = lookup
	return lookup, nil
}

func (b *books) buildHabits() (habitsLookup, error) {
	type filedThere struct{ all, byPerson int }
	past := map[habitWay]map[string]filedThere{}
	doubts := map[habitWay]bool{}
	if err := b.eachTxn(func(t domain.Transaction) error {
		if t.CategoryID == "" && t.Filing == domain.FilingRefused && !t.IsTransfer() {
			doubts[habitWay{b.shop(t), !t.Amount.IsNegative()}] = true
		}
		if _, ok := b.category[t.CategoryID]; !ok || t.IsTransfer() || t.CorrectsBalance() || t.HasSplits() {
			return nil
		}
		way := habitWay{b.shop(t), !t.Amount.IsNegative()}
		if past[way] == nil {
			past[way] = map[string]filedThere{}
		}
		n := past[way][t.CategoryID]
		n.all++
		if t.Reviewed {
			n.byPerson++
		}
		past[way][t.CategoryID] = n
		return nil
	}); err != nil {
		return nil, err
	}
	resolved := make(map[habitWay]kernelread.Habit, len(past))
	for way, counts := range past {
		if way.shop == "" {
			continue
		}
		most, byPerson, total := kernelread.Habit{}, 0, 0
		for id, n := range counts {
			total += n.all
			if n.all > most.Count {
				most.CategoryID, most.Count, byPerson = id, n.all, n.byPerson
			}
		}
		if 2*most.Count <= total {
			continue
		}
		most.Sure = most.Count == total && byPerson >= kernelread.SureAfter && !doubts[way]
		resolved[way] = most
	}
	return func(shop string, comesIn bool) (kernelread.Habit, bool) {
		if shop == "" {
			return kernelread.Habit{}, false
		}
		h, ok := resolved[habitWay{shop, comesIn}]
		return h, ok
	}, nil
}

// suggest returns the category a transaction without one would get: what a rule says, where this
// payee was filed before, what the service for categories was sure of when it was last asked, a category
// that the payee is named like, or what the app knows of the shop. Nothing is sent for it.
func (b *books) suggest(t domain.Transaction) (*Suggestion, error) {
	if !b.unfiled(t) {
		return nil, nil
	}
	t.CategoryID = "" // it may have one that is gone
	filer, err := b.rulesOf()
	if err != nil {
		return nil, err
	}
	rule := filer.Decide(t).By(rules.SetsCategory)
	if rule != nil && rule.ID != "" {
		return b.suggestion(rule.SetCategoryID, WhyRule, 0, ruleText(*rule), true), nil
	}
	habits, err := b.habitsOf()
	if err != nil {
		return nil, err
	}
	if habit, ok := habits(b.shop(t), !t.Amount.IsNegative()); ok {
		return b.suggestion(habit.CategoryID, WhyBefore, habit.Count, "", habit.Sure), nil
	}
	if category, err := b.smart(t); err != nil {
		return nil, err
	} else if category != "" {
		return b.suggestion(category, WhySmart, 0, "", false), nil
	}
	if rule != nil && b.category[rule.SetCategoryID].Kind == kindFor(t) {
		return b.suggestion(rule.SetCategoryID, WhyKnown, 0, "", false), nil
	}
	known, ok := catsuggest.Resolve(catsuggest.Input{Payee: cmp.Or(t.Payee, t.Desc), Desc: t.Desc, AmountMinor: t.Amount.Amount, Categories: b.categories})
	if !ok {
		return nil, nil
	}
	return b.suggestion(known.CategoryID, WhyKnown, 0, "", false), nil
}

func (b *books) suggestion(categoryID string, why Why, count int, text string, sure bool) *Suggestion {
	return &Suggestion{CategoryID: categoryID, Category: b.category[categoryID].Name, Why: why, Count: count, Text: text, Sure: sure}
}

// ruleText is what a rule looks for, to name it by.
func ruleText(r rules.Rule) string {
	if r.Match != "" {
		return r.Match
	}
	for _, c := range r.Conditions {
		if c.Value != "" {
			return c.Value
		}
	}
	return ""
}

func kindFor(t domain.Transaction) domain.CategoryKind {
	if t.Amount.IsPositive() {
		return domain.KindIncome
	}
	return domain.KindExpense
}
