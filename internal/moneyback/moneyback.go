// SPDX-License-Identifier: MIT

// Package moneyback holds the two rules about money back and categories.
//
// Money that comes in under a category for spending is money back, whoever or whatever files it there, until a
// person says that it is income. Marked and File keep this rule. A payment that is filed already keeps its mark.
//
// Money back has no income category, whole or in a part of a split. It lowers the spending of its category, so
// $100 of salary would show as -$100 spent under Salary. This rule is kept wherever a payment can change: by a reaction of internal/kernel/transactions after every
// command, by internal/store when a household is opened or restored, and by internal/syncengine for what
// another device sends. What was taken off is remembered, and comes back when the mark goes or when the
// category is one for spending again.
package moneyback

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
)

const keyPrefix = "cashflux:money-back:"

// Key is the name of the value with the Aside of a payment.
func Key(transactionID string) string { return keyPrefix + transactionID }

// Kept reports whether the text of a stored household has an Aside of any payment. It is much quicker than
// reading the household.
func Kept(household []byte) bool { return bytes.Contains(household, []byte(keyPrefix)) }

// Aside are the categories that were taken off a payment, or off the lines of its split. A line that kept
// its own is "".
type Aside struct {
	Category string   `json:"category,omitempty"`
	Lines    []string `json:"lines,omitempty"`
}

// Read returns the Aside in a stored value. Nothing stored is an empty one.
func Read(raw string) (Aside, error) {
	var out Aside
	if raw == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return Aside{}, fmt.Errorf("moneyback: read the categories taken off: %w", err)
	}
	return out, nil
}

// String returns the stored form, which is "" when there is nothing to remember.
func (a Aside) String() string {
	if a.Empty() {
		return ""
	}
	raw, _ := json.Marshal(a) // texts only, which cannot fail
	return string(raw)
}

// Empty reports whether nothing was taken off.
func (a Aside) Empty() bool {
	return a.Category == "" && !slices.ContainsFunc(a.Lines, func(id string) bool { return id != "" })
}

// Move puts another category in the place of one. An empty to only takes it away.
func (a Aside) Move(from, to string) Aside {
	if a.Category == from {
		a.Category = to
	}
	a.Lines = slices.Clone(a.Lines)
	for i, id := range a.Lines {
		if id == from {
			a.Lines[i] = to
		}
	}
	return a
}

// Kinds says of a category whether it is for income, and whether it exists.
type Kinds func(categoryID string) (income, exists bool)

// KindsOf returns the Kinds of some categories.
func KindsOf(categories []domain.Category) Kinds {
	income := make(map[string]bool, len(categories))
	for _, c := range categories {
		income[c.ID] = c.Kind == domain.KindIncome
	}
	return func(id string) (bool, bool) { is, there := income[id]; return is, there }
}

// Marked reports whether money under a category is marked as money back: what comes in under one for spending is,
// and what comes in under one for income is not. Without a category that exists, the mark stays as it was.
func Marked(was, comesIn bool, categoryID string, kinds Kinds) bool {
	income, exists := kinds(categoryID)
	if !comesIn {
		return false
	}
	return was && !exists || exists && !income
}

// File puts a whole payment of an account under a category and marks it as Marked says. One that is there
// already stays as it is, because a person may have said that it is income. A transfer and the correction of a
// balance get no mark, and neither does a payment of a debt that still keeps what is owed above zero: there a
// purchase is above zero (package debtsign).
func File(t *domain.Transaction, categoryID string, account domain.Account, kinds Kinds) {
	if t.CategoryID == categoryID {
		return
	}
	t.CategoryID = categoryID
	if t.TakesCategory() && account.InflowSign() > 0 {
		t.MoneyBack = Marked(t.MoneyBack, t.Amount.IsPositive(), categoryID, kinds)
	}
}

// Wrong reports whether a payment is money back under an income category.
func Wrong(t domain.Transaction, kinds Kinds) bool {
	return len(Unfit(t, kinds)) > 0
}

// Unfit returns the ids of the income categories that a payment which is money back is under, each once.
func Unfit(t domain.Transaction, kinds Kinds) []string {
	if !t.IsMoneyBack() {
		return nil
	}
	var out []string
	add := func(id string) {
		if income, _ := kinds(id); income && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	add(t.CategoryID)
	for _, line := range t.Splits {
		add(line.CategoryID)
	}
	return out
}

// Mend takes the income categories off a payment that is money back and adds them to what was taken off
// before. A category that is for spending by now goes back to where nobody chose another one. A payment that
// is not money back stays as it is.
func Mend(t domain.Transaction, was Aside, kinds Kinds) (domain.Transaction, Aside) {
	if !t.IsMoneyBack() {
		return t, was
	}
	one := func(now, aside string) (string, string) {
		if income, _ := kinds(now); income {
			return "", now
		}
		if now != "" {
			return now, ""
		}
		if income, exists := kinds(aside); exists && !income {
			return aside, ""
		}
		return "", aside
	}
	next := was
	if t.HasSplits() {
		// The category of the whole payment does not count now. It can only come back without the split.
		if income, _ := kinds(t.CategoryID); income {
			t.CategoryID, next.Category = "", t.CategoryID
		}
	} else {
		t.CategoryID, next.Category = one(t.CategoryID, was.Category)
	}
	if len(t.Splits) == 0 {
		next.Lines = nil
		return t, next
	}
	t.Splits, next.Lines = slices.Clone(t.Splits), make([]string, len(t.Splits))
	for i := range t.Splits {
		aside := ""
		if len(was.Lines) == len(t.Splits) {
			aside = was.Lines[i]
		}
		t.Splits[i].CategoryID, next.Lines[i] = one(t.Splits[i].CategoryID, aside)
	}
	if !slices.ContainsFunc(next.Lines, func(id string) bool { return id != "" }) {
		next.Lines = nil
	}
	return t, next
}

// Restore puts back what was taken off a payment that is income again, where nobody chose another category
// since. A category that is gone, or not for income any more, does not come back.
func Restore(t domain.Transaction, was Aside, kinds Kinds) domain.Transaction {
	if t.IsTransfer() || !t.Amount.IsPositive() || t.IsMoneyBack() {
		return t
	}
	back := func(now, aside string) string {
		if income, _ := kinds(aside); now == "" && income {
			return aside
		}
		return now
	}
	if !t.HasSplits() {
		t.CategoryID = back(t.CategoryID, was.Category)
	}
	if len(t.Splits) > 0 && len(t.Splits) == len(was.Lines) {
		t.Splits = slices.Clone(t.Splits)
		for i := range t.Splits {
			t.Splits[i].CategoryID = back(t.Splits[i].CategoryID, was.Lines[i])
		}
	}
	return t
}

// Same reports whether two payments have the same categories.
func Same(a, b domain.Transaction) bool {
	return a.CategoryID == b.CategoryID && slices.EqualFunc(a.Splits, b.Splits, func(x, y domain.CategorySplit) bool { return x.CategoryID == y.CategoryID })
}
