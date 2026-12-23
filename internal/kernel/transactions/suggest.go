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

// sureAfter is how many transactions of a payee that are all filed in one category make it a sure
// suggestion.
const sureAfter = 3

// filed is a payee together with the direction of the money, because money back is not filed like a
// purchase.
type filed struct {
	shop string
	flow Flow
}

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
	if category, count, only := b.before(t); category != "" {
		return b.suggestion(category, WhyBefore, count, "", only && count >= sureAfter), nil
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

// before returns the category in which most transactions of the payee are filed, how many, and
// whether they are the only ones. A payee that goes to several categories evenly suggests none.
func (b *books) before(t domain.Transaction) (categoryID string, count int, only bool) {
	if b.history == nil {
		b.history = make(map[filed]map[string]int)
		for _, past := range b.all {
			if _, known := b.category[past.CategoryID]; !known || past.IsTransfer() || past.HasSplits() {
				continue
			}
			key := filed{b.shop(past), flowOf(past)}
			if b.history[key] == nil {
				b.history[key] = make(map[string]int)
			}
			b.history[key][past.CategoryID]++
		}
	}
	key := filed{b.shop(t), flowOf(t)}
	if key.shop == "" {
		return "", 0, false
	}
	total := 0
	for id, n := range b.history[key] {
		total += n
		if n > count {
			categoryID, count = id, n
		}
	}
	if 2*count <= total {
		return "", 0, false
	}
	return categoryID, count, count == total
}

func kindFor(t domain.Transaction) domain.CategoryKind {
	if t.Amount.IsPositive() {
		return domain.KindIncome
	}
	return domain.KindExpense
}
