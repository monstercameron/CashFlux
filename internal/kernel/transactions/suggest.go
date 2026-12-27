// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"

	"github.com/monstercameron/CashFlux/internal/catsuggest"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/payeealias"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/rules"
)

// rulesOf returns what applies the household's rules, reusing the accounts, categories, members,
// payee aliases, and base currency already loaded into b instead of re-reading them.
func (b *books) rulesOf() (*ruleapply.Filer, error) {
	if b.filer == nil {
		list, err := kernel.List(b.r, kernel.Rules)
		if err != nil {
			return nil, err
		}
		b.filer = ruleapply.New(ruleapply.Household{
			Rules:      list,
			Categories: b.categories,
			Accounts:   b.accounts,
			Members:    b.members,
			Names:      b.aliases,
			Currency:   b.rates.Base,
		})
	}
	return b.filer, nil
}

// habitsOf returns where the household files its payees. It is kept until a transaction, a category or a
// name changes.
func (b *books) habitsOf() (*kernelread.HabitBook, error) {
	if b.habits != nil {
		return b.habits, nil
	}
	learned, err := kernel.Cached(b.r, "transactions.habits", "", habitsDeps, nil, func() (*kernelread.HabitBook, error) {
		categories, err := kernel.List(b.r, kernel.Categories)
		if err != nil {
			return nil, err
		}
		aliases, err := kernel.List(b.r, kernel.PayeeAliases)
		if err != nil {
			return nil, err
		}
		own := &books{r: b.r, now: b.now, today: b.today, names: payeealias.NewResolver(aliases)}
		builder := kernelread.NewHabitBuilder(categories, own.shop)
		if err := kernel.Each(b.r, kernel.Transactions, func(t domain.Transaction) error {
			builder.Add(t)
			return nil
		}); err != nil {
			return nil, err
		}
		book := builder.Build().HabitBook
		return &book, nil
	})
	if err != nil {
		return nil, err
	}
	b.habits = learned
	return learned, nil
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
	if habit, ok := habits.Named(b.shop(t), !t.Amount.IsNegative()); ok {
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
